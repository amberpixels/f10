package now

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/apiclient"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/seam"
)

// pickAPI stands in for the daemon: what it was asked and what it answers.
type pickAPI struct {
	f10v1connect.UnimplementedDayServiceHandler

	opened    []*f10v1.Pick
	owed      *f10v1.Pick
	refuse    error
	reads     []*f10v1.Pick // GetPick's answers in order, the last one repeated
	waited    int
	answered  []*f10v1.AnswerPickRequest
	won       bool
	winner    *f10v1.Pick
	cancelled []string
}

func (a *pickAPI) OpenPick(
	_ context.Context, req *connect.Request[f10v1.OpenPickRequest],
) (*connect.Response[f10v1.OpenPickResponse], error) {
	if a.refuse != nil {
		return nil, a.refuse
	}

	if a.owed != nil {
		return connect.NewResponse(&f10v1.OpenPickResponse{Answered: a.owed}), nil
	}

	a.opened = append(a.opened, req.Msg.GetPick())

	return connect.NewResponse(&f10v1.OpenPickResponse{Pick: &f10v1.Pick{Id: "p1"}}), nil
}

func (a *pickAPI) GetPick(
	_ context.Context, req *connect.Request[f10v1.GetPickRequest],
) (*connect.Response[f10v1.GetPickResponse], error) {
	if req.Msg.GetWait() {
		a.waited++
	}

	p := a.reads[0]
	if len(a.reads) > 1 {
		a.reads = a.reads[1:]
	}

	return connect.NewResponse(&f10v1.GetPickResponse{Pick: p}), nil
}

func (a *pickAPI) AnswerPick(
	_ context.Context, req *connect.Request[f10v1.AnswerPickRequest],
) (*connect.Response[f10v1.AnswerPickResponse], error) {
	a.answered = append(a.answered, req.Msg)

	return connect.NewResponse(&f10v1.AnswerPickResponse{Pick: a.winner, Won: a.won}), nil
}

func (a *pickAPI) CancelPick(
	_ context.Context, req *connect.Request[f10v1.CancelPickRequest],
) (*connect.Response[f10v1.CancelPickResponse], error) {
	a.cancelled = append(a.cancelled, req.Msg.GetId())

	return connect.NewResponse(&f10v1.CancelPickResponse{
		Pick: &f10v1.Pick{Id: req.Msg.GetId(), State: f10v1.PickState_PICK_STATE_CANCELLED},
	}), nil
}

// pickEnv serves api in process and swaps the page and the browser.
// opened is the links the browser was handed.
func pickEnv(t *testing.T, api *pickAPI, page daemon.Dashboard) *[]string {
	t.Helper()

	mux := http.NewServeMux()
	mux.Handle(f10v1connect.NewDayServiceHandler(api))

	var links []string

	seam.Swap(t, &apiclient.Local, func() http.Handler { return mux })
	seam.Swap(t, &pickPage, func(context.Context) (daemon.Dashboard, error) { return page, nil })
	seam.Swap(t, &pickOpener, func() string { return "open" })
	seam.Swap(t, &pickBrowser, func(_ context.Context, link string) error {
		links = append(links, link)

		return nil
	})

	return &links
}

func runPick(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()

	var out bytes.Buffer

	cmd := Command()
	cmd.Writer, cmd.ErrWriter, cmd.Reader = &out, &out, strings.NewReader(stdin)

	err := cmd.Run(t.Context(), append([]string{"now", "pick"}, args...))

	return out.String(), err
}

const offerJSON = `{
  "report": "# Standup\n\n## Next\n<!-- next -->\n",
  "projects": [{"name": "shop", "tasks": [
    {"task": {"id": "AB-1", "title": "First", "url": "https://example.com/AB-1"},
     "checkout": "/w/shop", "section": "near", "why": "its request is green", "line": "- AB-1 First"}
  ]}]
}`

var served = daemon.Dashboard{Addr: "127.0.0.1:7411", Code: "abc", NamesProjects: true}

func TestPickOpenFromAFileAndFromStdin(t *testing.T) {
	file := filepath.Join(t.TempDir(), "offer.json")
	if err := os.WriteFile(file, []byte(offerJSON), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, c := range map[string]struct {
		stdin string
		arg   string
	}{"a file": {"", file}, "stdin": {offerJSON, "-"}} {
		api := &pickAPI{}
		links := pickEnv(t, api, served)

		out, err := runPick(t, c.stdin, "open", c.arg)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}

		const link = "http://127.0.0.1:7411/pick/p1#code=abc"
		if out != "pick: p1\nlink: "+link+"\n" {
			t.Errorf("%s printed %q", name, out)
		}

		if len(*links) != 1 || (*links)[0] != link {
			t.Errorf("%s: the browser was handed %v", name, *links)
		}

		if len(api.opened) != 1 || api.opened[0].GetProjects()[0].GetTasks()[0].GetWhy() != "its request is green" {
			t.Errorf("%s: the daemon was sent %v", name, api.opened)
		}
	}
}

func TestPickOpenWithLinkOpensNothing(t *testing.T) {
	api := &pickAPI{}
	links := pickEnv(t, api, served)
	seam.Swap(t, &pickOpener, func() string { return "" })

	out, err := runPick(t, offerJSON, "open", "--link", "-")
	if err != nil || !strings.Contains(out, "link: http://127.0.0.1:7411/pick/p1#code=abc") || len(*links) != 0 {
		t.Errorf("--link: %q, %v, opened %v", out, err, *links)
	}
}

// An older daemon runs on for a while after an update, and its page reads the
// pick from the query.
func TestPickOpenOnAnOlderDaemon(t *testing.T) {
	links := pickEnv(t, &pickAPI{}, daemon.Dashboard{Addr: served.Addr, Code: served.Code})

	if _, err := runPick(t, offerJSON, "open", "-"); err != nil ||
		!slices.Equal(*links, []string{"http://127.0.0.1:7411/pick?id=p1#code=abc"}) {
		t.Errorf("opened %v, %v", *links, err)
	}
}

// With no page to open, nothing is saved, and the command says why and
// exits zero: the standup then asks in the chat.
func TestPickOpenWithNoPageSavesNothing(t *testing.T) {
	for name, set := range map[string]func(t *testing.T){
		"the daemon serves no page": func(t *testing.T) {
			seam.Swap(t, &pickPage, func(context.Context) (daemon.Dashboard, error) {
				return daemon.Dashboard{Reason: "port 7411 is taken"}, nil
			})
		},
		"the daemon did not start": func(t *testing.T) {
			seam.Swap(t, &pickPage, func(context.Context) (daemon.Dashboard, error) {
				return daemon.Dashboard{}, errors.New("the daemon did not start")
			})
		},
		"no opener": func(t *testing.T) { seam.Swap(t, &pickOpener, func() string { return "" }) },
	} {
		t.Run(name, func(t *testing.T) {
			api := &pickAPI{}
			pickEnv(t, api, served)
			set(t)

			out, err := runPick(t, offerJSON, "open", "-")
			if err != nil || !strings.HasPrefix(out, "page: none - ") || len(api.opened) != 0 {
				t.Errorf("%q, %v, saved %d", out, err, len(api.opened))
			}
		})
	}

	// a browser that fails after the save cancels the pick it opened
	api := &pickAPI{}
	pickEnv(t, api, served)
	seam.Swap(t, &pickBrowser, func(context.Context, string) error { return errors.New("exit status 1") })

	out, err := runPick(t, offerJSON, "open", "-")
	if err != nil || !strings.HasPrefix(out, "page: none - the browser did not open") ||
		len(api.cancelled) != 1 || api.cancelled[0] != "p1" {
		t.Errorf("a failing browser: %q, %v, cancelled %v", out, err, api.cancelled)
	}
}

func TestPickOpenRefusals(t *testing.T) {
	api := &pickAPI{refuse: connect.NewError(connect.CodeInvalidArgument,
		errors.New(`projects[0].tasks[0]: "AB 1" is not a task id`))}
	pickEnv(t, api, served)

	if out, err := runPick(
		t,
		offerJSON,
		"open",
		"-",
	); err == nil ||
		!strings.Contains(err.Error(), "projects[0].tasks[0]") {
		t.Errorf("a refused offer: %q, %v", out, err)
	}

	for name, body := range map[string]string{
		"a misspelt key": `{"projects": [{"nam": "shop"}]}`,
		"not JSON":       `report: hello`,
	} {
		if _, err := runPick(t, body, "open", "-"); err == nil {
			t.Errorf("%s was read", name)
		}
	}

	if _, err := runPick(t, "", "open"); err == nil {
		t.Error("open with no argument ran")
	}
}

// An answer the page took while no standup waited is handed over in place
// of a new pick.
func TestPickOpenHandsOverAnOwedAnswer(t *testing.T) {
	api := &pickAPI{owed: &f10v1.Pick{Id: "p0", State: f10v1.PickState_PICK_STATE_ANSWERED}}
	links := pickEnv(t, api, served)

	out, err := runPick(t, offerJSON, "open", "-")
	if err != nil || out != "answered: p0\n" || len(*links) != 0 {
		t.Errorf("an owed answer: %q, %v, opened %v", out, err, *links)
	}
}

func answeredPick(way f10v1.PickWay) *f10v1.Pick {
	return &f10v1.Pick{
		Id: "p1", State: f10v1.PickState_PICK_STATE_ANSWERED,
		Answer: &f10v1.PickAnswer{
			Way: way, Text: "the report",
			Picked: []*f10v1.PickChoice{{Project: "shop", Tasks: []string{"AB-1"}}},
		},
	}
}

func outcome(t *testing.T, out string) Outcome {
	t.Helper()

	var o Outcome
	if err := json.Unmarshal([]byte(out), &o); err != nil {
		t.Fatalf("%q: %v", out, err)
	}

	return o
}

func TestWaitReturnsOnAnAnswerAndOnACancel(t *testing.T) {
	open := &f10v1.Pick{Id: "p1", State: f10v1.PickState_PICK_STATE_OPEN}

	for name, c := range map[string]struct {
		last *f10v1.Pick
		want Outcome
	}{
		"an answer": {answeredPick(f10v1.PickWay_PICK_WAY_PAGE), Outcome{
			ID: "p1", State: "answered", Way: "page", Text: "the report",
		}},
		"a cancel": {&f10v1.Pick{Id: "p1", State: f10v1.PickState_PICK_STATE_CANCELLED}, Outcome{
			ID: "p1", State: "cancelled",
		}},
	} {
		reads := []*f10v1.Pick{open, open, c.last}
		n := 0

		p, err := Wait(t.Context(), func(context.Context) (*f10v1.Pick, error) {
			n++

			return reads[n-1], nil
		}, time.Millisecond, time.Second)
		if err != nil || n != 3 {
			t.Fatalf("%s: %d reads, %v", name, n, err)
		}

		got := OutcomeOf(p)
		if got.ID != c.want.ID || got.State != c.want.State || got.Way != c.want.Way || got.Text != c.want.Text {
			t.Errorf("%s = %+v", name, got)
		}
	}
}

// A daemon that stops for a moment does not end the wait. One that stays
// down does, and a pick that is gone ends it at once.
func TestWaitThroughADaemonRestart(t *testing.T) {
	down := connect.NewError(connect.CodeUnavailable, errors.New("no daemon"))
	n := 0

	p, err := Wait(t.Context(), func(context.Context) (*f10v1.Pick, error) {
		n++
		if n < 3 {
			return nil, down
		}

		return answeredPick(f10v1.PickWay_PICK_WAY_PAGE), nil
	}, time.Millisecond, time.Second)
	if err != nil || p.GetId() != "p1" {
		t.Errorf("after a restart: %v, %v", p, err)
	}

	if _, err := Wait(t.Context(), func(context.Context) (*f10v1.Pick, error) { return nil, down },
		time.Millisecond, 5*time.Millisecond); err == nil {
		t.Error("a daemon that stays down never ended the wait")
	}

	n = 0

	_, err = Wait(t.Context(), func(context.Context) (*f10v1.Pick, error) {
		n++

		return nil, connect.NewError(connect.CodeNotFound, errors.New("no pick p9"))
	}, time.Millisecond, time.Second)
	if err == nil || n != 1 {
		t.Errorf("a pick that is gone: %d reads, %v", n, err)
	}
}

// The command's reads are the standup's own, and an answered pick prints
// at once.
func TestPickWaitCommand(t *testing.T) {
	api := &pickAPI{reads: []*f10v1.Pick{answeredPick(f10v1.PickWay_PICK_WAY_PAGE)}}
	pickEnv(t, api, served)

	out, err := runPick(t, "", "wait", "p1")
	if err != nil {
		t.Fatal(err)
	}

	o := outcome(t, out)
	if o.State != "answered" || o.Way != "page" || o.Picked[0].Tasks[0] != "AB-1" || o.Won != nil || api.waited != 1 {
		t.Errorf("wait printed %+v after %d waiting reads", o, api.waited)
	}
}

func TestPickAnswerWinningAndLosing(t *testing.T) {
	const answer = `{"picked": [{"project": "shop", "tasks": ["AB-1"]}], "text": "from the chat"}`

	api := &pickAPI{won: true, winner: answeredPick(f10v1.PickWay_PICK_WAY_CHAT)}
	pickEnv(t, api, served)

	out, err := runPick(t, answer, "answer", "p1", "-")
	if err != nil {
		t.Fatal(err)
	}

	if o := outcome(t, out); o.Won == nil || !*o.Won || o.Way != "chat" {
		t.Errorf("a winning answer printed %+v", o)
	}

	sent := api.answered[0]
	if sent.GetId() != "p1" || sent.GetWay() != f10v1.PickWay_PICK_WAY_CHAT || sent.GetText() != "from the chat" ||
		sent.GetPicked()[0].GetTasks()[0] != "AB-1" {
		t.Errorf("the daemon was sent %v", sent)
	}

	api = &pickAPI{won: false, winner: answeredPick(f10v1.PickWay_PICK_WAY_PAGE)}
	pickEnv(t, api, served)

	out, err = runPick(t, answer, "answer", "p1", "-")
	if err != nil {
		t.Fatal(err)
	}

	if o := outcome(t, out); o.Won == nil || *o.Won || o.Way != "page" || o.Text != "the report" {
		t.Errorf("a losing answer printed %+v, want the page's", o)
	}

	if _, err := runPick(t, `{"picked": []}`, "answer", "p1", "-"); err == nil {
		t.Error("an answer with no text was sent")
	}
}

func TestPickCancel(t *testing.T) {
	api := &pickAPI{}
	pickEnv(t, api, served)

	out, err := runPick(t, "", "cancel", "p1")
	if err != nil || outcome(t, out).State != "cancelled" || len(api.cancelled) != 1 {
		t.Errorf("cancel: %q, %v", out, err)
	}
}
