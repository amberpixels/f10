package main

import (
	"bufio"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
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
	return slices.Sorted(maps.Keys(l.Files))
}

// promptSkill is the f10 skill a typed prompt opens with, "" for none.
var promptSkill = regexp.MustCompile(`^\s*/f10:([a-z-]+)`)

// startLoad is what a run loads outside its transcript. claude -p never
// prints a prompt's skill expansion, so each prompt's SKILL.md counts from
// the plugin. A typed skill's ! line runs before the model, so every preamble
// counts from the state dir's logs.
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

var preambleBlock = regexp.MustCompile(`(?s)=== f10 preamble:.*?=== end f10 preamble ===`)

// transcriptLoad is the prose a run loaded through its tools: the results of
// its plumbing calls (ids) and the body of each skill launched mid-run. A
// body's preamble block is left out, because the state dir's log counted it.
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
				l.add(len(strings.Fields(text)), proseFiles(text)...)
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

// proseFiles names the plugin files a plumbing call's result printed, by the
// section labels the build writes (=== steps/review.md ===). A result with no
// label, such as a workbook procedure or the project load, names none.
func proseFiles(result string) []string {
	var files []string

	for line := range strings.Lines(result) {
		if label, ok := edition.SectionLabel(strings.TrimRight(line, "\n")); ok {
			files = append(files, label)
		}
	}

	return files
}
