package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/preamble"
)

// A Load is the plugin prose a run handed the model: the words and the files
// they came from, relative to the plugin root.
type Load struct {
	Words int
	Files map[string]bool
}

func (l *Load) add(words int, files ...string) {
	if l.Files == nil {
		l.Files = map[string]bool{}
	}

	l.Words += words
	for _, f := range files {
		l.Files[f] = true
	}
}

func (l *Load) fileList() []string {
	return slices.Sorted(func(yield func(string) bool) {
		for f := range l.Files {
			if !yield(f) {
				return
			}
		}
	})
}

// promptSkill is the f10 skill a typed prompt opens with, "" for none.
var promptSkill = regexp.MustCompile(`^\s*/f10:([a-z-]+)`)

// startLoad is what a run loads outside its transcript: each prompt's own
// SKILL.md, whose expansion claude -p never prints, and every preamble the
// state dir's logs recorded, since a typed skill's ! line runs before the model.
func startLoad(plugin, stateDir string, prompts []string) Load {
	var l Load

	for _, p := range prompts {
		if m := promptSkill.FindStringSubmatch(p); m != nil {
			rel := "skills/" + m[1] + "/SKILL.md"
			if body, err := os.ReadFile(filepath.Join(plugin, rel)); err == nil {
				l.add(len(strings.Fields(string(body))), rel)
			}
		}
	}

	logs, _ := filepath.Glob(filepath.Join(stateDir, "*"+preamble.RecordExt))
	for _, path := range logs {
		f, err := os.Open(path)
		if err != nil {
			continue
		}

		sc := bufio.NewScanner(f)
		for sc.Scan() {
			var r preamble.Record
			if json.Unmarshal(sc.Bytes(), &r) == nil {
				l.add(r.Words, r.Files...)
			}
		}

		_ = f.Close()
	}

	return l
}

// stepName is a load's step argument, not a redirect or a flag after it
var stepName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// readLineNumbers is the number the Read tool puts before each line, which
// would count as a word of the file
var readLineNumbers = regexp.MustCompile(`(?m)^\s*\d+\t`)

var preambleBlock = regexp.MustCompile(`(?s)=== f10 preamble:.*?=== end f10 preamble ===`)

// transcriptLoad is the prose a run loaded through its tools: the results of
// its plumbing calls (ids) and the body of each skill launched mid-run, less
// any preamble block in it, which the state dir's log already counted.
// Subagents are left out: their loads fill a context of their own.
func transcriptLoad(events []event, ids map[string]bool) Load {
	var (
		l      Load
		calls  = map[string]eventBlock{}
		skills []string // launched skills whose body is still to come
	)

	for _, e := range events {
		if e.subagent() || e.Message == nil {
			continue
		}

		for _, b := range e.tools() {
			calls[b.ID] = b
		}

		if e.Type != "user" {
			continue
		}

		for _, b := range e.Message.Content {
			switch {
			case b.Type == "tool_result" && ids[b.ToolUseID]:
				call := calls[b.ToolUseID]
				if call.Name == "Skill" {
					skills = append(skills, strings.TrimPrefix(toolInput(call.Input)["skill"], "/"))

					continue
				}

				text := b.resultText()
				if call.Name == "Read" {
					text = readLineNumbers.ReplaceAllString(text, "")
				}

				l.add(len(strings.Fields(text)), proseFiles(call, text)...)
			case b.Type == "text" && len(skills) > 0:
				body := preambleBlock.ReplaceAllString(b.Text, "")
				name := strings.TrimPrefix(skills[0], "f10:")
				l.add(len(strings.Fields(body)), "skills/"+name+"/SKILL.md")
				skills = skills[1:]
			}
		}
	}

	return l
}

// proseFiles names the plugin files a plumbing call loaded, relative to the
// plugin root, as far as its input and output say.
func proseFiles(call eventBlock, result string) []string {
	in := toolInput(call.Input)

	switch call.Name {
	case "Read":
		return pluginRel(in["file_path"])
	case "Bash":
		var files []string

		for _, seg := range splitChain(in["command"]) {
			words := strings.Fields(seg)
			if len(words) == 0 {
				continue
			}

			switch filepath.Base(words[0]) {
			case "cat":
				for _, w := range words[1:] {
					files = append(files, pluginRel(strings.Trim(w, `'"`))...)
				}
			case "f10-load-project.sh":
				for _, s := range words[1:] {
					if stepName.MatchString(s) {
						files = append(files, "steps/"+s+".md")
					}
				}
			case "f10-load-conventions.sh":
				for line := range strings.Lines(result) {
					if rest, ok := strings.CutPrefix(line, "carries:"); ok {
						for n := range strings.FieldsSeq(rest) {
							files = append(files, "conventions/"+n+".md")
						}

						break
					}
				}
			}
		}

		return files
	}

	return nil
}

// pluginRel is path from its plugin prose directory on, none when it is not
// under one.
func pluginRel(path string) []string {
	for _, d := range plumbingDirs {
		if i := strings.LastIndex(path, d); i >= 0 {
			return []string{path[i+1:]}
		}
	}

	return nil
}
