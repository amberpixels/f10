package hostops

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/amberpixels/f10/cli/internal/callout"
)

var (
	hashMention = regexp.MustCompile(`(?:^|[^\w&/])#(\d+)\b`)
	linkMention = regexp.MustCompile(`/(?:issues|work_items)/(\d+)\b`)
)

// MentionsIn is the task ids body names outside its After: line and the
// original request's callout, in the project's id format, each once. A
// tracker that is the host's issues also names a task as #12 or by its url.
func MentionsIn(body, prefix string, hostIssues bool) []string {
	var out []string

	add := func(number string) {
		id := number
		if prefix != "" {
			id = prefix + "-" + number
		}

		if !slices.Contains(out, id) {
			out = append(out, id)
		}
	}

	var ids *regexp.Regexp
	if prefix != "" {
		ids = regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(prefix) + `-(\d+)\b`)
	}

	for _, line := range callout.Outside(body) {
		if AfterID(line) != "" {
			continue
		}

		if ids != nil {
			for _, m := range ids.FindAllStringSubmatch(line, -1) {
				add(m[1])
			}
		}

		if !hostIssues {
			continue
		}

		for _, re := range []*regexp.Regexp{hashMention, linkMention} {
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				add(m[1])
			}
		}
	}

	return out
}

// SettleLinks writes each row's parent and mentions in the project's id
// format, reading the mentions from a body where the row carries none. A
// task never names itself.
func SettleLinks(rows []Row, prefix string, hostIssues bool) []Row {
	inFormat := func(id string) string {
		id = strings.TrimPrefix(strings.TrimSpace(id), "#")
		if _, err := strconv.Atoi(id); err == nil && prefix != "" {
			return prefix + "-" + id
		}

		return id
	}

	for i, r := range rows {
		rows[i].Parent = inFormat(r.Parent)

		mentions := r.Mentions
		if len(mentions) == 0 {
			mentions = MentionsIn(r.Body, prefix, hostIssues)
		}

		var kept []string

		for _, m := range mentions {
			if m = inFormat(m); m != "" && !strings.EqualFold(m, r.ID) && !slices.Contains(kept, m) {
				kept = append(kept, m)
			}
		}

		rows[i].Mentions = kept
	}

	return rows
}
