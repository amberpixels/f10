package api

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/gitx/gitxtest"
	"github.com/amberpixels/f10/cli/internal/seam"
	"github.com/amberpixels/f10/cli/internal/shell"
)

// keySup's newest session was registered by a project that passes the API
// key on.
type keySup struct{ fakeSup }

func (*keySup) SessionEnv() []string {
	return []string{"PATH=/usr/bin:/bin", "ANTHROPIC_API_KEY=k", "CLAUDE_CONFIG_DIR=/c"}
}

func TestExplainServiceOverTheWire(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "widgets")
	repo := gitxtest.Init(t, dir, "main")
	write(
		t,
		filepath.Join(dir, ".f10", "instructions", "project.md"),
		"---\ntracker:\n  kind: files\n  id: AB-###\n---\n# w\n",
	)
	write(t, filepath.Join(dir, ".git", "info", "exclude"), ".f10/\n")
	write(t, filepath.Join(dir, ".f10", "plans", "AB-1.md"), "# the plan\n")
	repo.Commit("2026-12-28T10:00:00", "a.txt", "a", "first")

	var env []string

	seam.Swap(t, &shell.LookPath, func(string) (string, error) { return "/bin/claude", nil })
	seam.Swap(t, &shell.CaptureGroup,
		func(ctx context.Context, _, _, _ string, args ...string) (shell.Result, error) {
			env = shell.EnvOf(ctx)
			out := `{"title":"T","intro":"","beats":["one"],"paths":[]}`

			if strings.Contains(strings.Join(args, " "), `"answer"`) {
				out = `{"answer":"because"}`
			}

			return shell.Result{Stdout: `{"structured_output":` + out + `}`}, nil
		})

	sup := &keySup{}
	srv := httptest.NewServer(Handler(sup))
	t.Cleanup(srv.Close)

	c := f10v1connect.NewExplainServiceClient(srv.Client(), srv.URL)
	recs := f10v1connect.NewRecordServiceClient(srv.Client(), srv.URL)

	ended := func(id string) *f10v1.ExplainRun {
		t.Helper()

		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			res, err := c.ListExplainRuns(
				t.Context(),
				connect.NewRequest(&f10v1.ListExplainRunsRequest{Project: dir, Run: id}),
			)
			if err != nil {
				t.Fatal(err)
			}

			if r := res.Msg.GetRuns()[0]; r.GetState() != f10v1.ExplainState_EXPLAIN_STATE_RUNNING {
				return r
			}
		}

		t.Fatal("the run never ended")

		return nil
	}

	start := func(req *f10v1.StartExplainRequest) (*f10v1.StartExplainResponse, error) {
		req.Project = dir
		// a remote caller's environment is not this machine's
		req.Caller = &f10v1.CallerContext{Env: []string{"PATH=/theirs"}}

		res, err := c.StartExplain(t.Context(), connect.NewRequest(req))
		if err != nil {
			return nil, err
		}

		return res.Msg, nil
	}

	plan := &f10v1.StartExplainRequest_File{File: &f10v1.TaskFile{
		Task: "AB-1", Kind: f10v1.ArtifactKind_ARTIFACT_KIND_PLAN, Name: "AB-1",
	}}

	got, err := start(&f10v1.StartExplainRequest{Subject: plan})
	if err != nil {
		t.Fatal(err)
	}

	run := ended(got.GetRun().GetId())
	if run.GetState() != f10v1.ExplainState_EXPLAIN_STATE_DONE || run.GetSubject() != "AB-1: Plan" ||
		run.GetTask() != "AB-1" {
		t.Fatalf("ended %v", run)
	}

	if want := []string{"PATH=/usr/bin:/bin", "CLAUDE_CONFIG_DIR=/c"}; !slices.Equal(env, want) {
		t.Errorf("the model ran in %q, want %q", env, want)
	}

	if got, err = start(
		&f10v1.StartExplainRequest{Subject: plan},
	); err != nil ||
		got.GetCurrent().GetName() != run.GetRecord() {
		t.Errorf("a second start: %v, %v", got, err)
	}

	again := &f10v1.StartExplainRequest{Subject: &f10v1.StartExplainRequest_Run{Run: run.GetId()}, Again: true}
	if got, err = start(again); err != nil {
		t.Fatal(err)
	}

	if r := ended(got.GetRun().GetId()); r.GetSubject() != run.GetSubject() || r.GetId() == run.GetId() {
		t.Errorf("the same subject again: %v", r)
	}

	asked, err := c.AskExplain(t.Context(), connect.NewRequest(&f10v1.AskExplainRequest{
		Project: dir, Name: run.GetRecord(), Beat: 1, Question: "why?",
	}))
	if err != nil {
		t.Fatal(err)
	}

	if q := ended(
		asked.Msg.GetRun().GetId(),
	); q.GetQuestion() != "why?" || q.GetRecord() != run.GetRecord() ||
		q.GetAsked() != "" {
		t.Errorf("the question's run %v", q)
	}

	rec, err := recs.GetRecord(t.Context(), connect.NewRequest(&f10v1.GetRecordRequest{
		Project: dir, Kind: f10v1.RecordKind_RECORD_KIND_EXPLAIN, Name: run.GetRecord(),
	}))
	if err != nil || len(rec.Msg.GetBeats()[0].GetQuestions()) != 1 {
		t.Errorf("the record after its question: %v, %v", rec, err)
	}

	for name, tc := range map[string]struct {
		req  *f10v1.StartExplainRequest
		want connect.Code
	}{
		"nothing": {&f10v1.StartExplainRequest{}, connect.CodeInvalidArgument},
		"outside": {
			&f10v1.StartExplainRequest{Subject: &f10v1.StartExplainRequest_Text{Text: "/etc/hosts"}},
			connect.CodeInvalidArgument,
		},
		"no such file": {&f10v1.StartExplainRequest{Subject: &f10v1.StartExplainRequest_File{File: &f10v1.TaskFile{
			Task: "AB-1", Kind: f10v1.ArtifactKind_ARTIFACT_KIND_PLAN, Name: "../AB-1",
		}}}, connect.CodeNotFound},
	} {
		if _, err := start(tc.req); connect.CodeOf(err) != tc.want {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}

	sup.stopping = daemon.ErrStopping

	if _, err := start(&f10v1.StartExplainRequest{
		Subject: &f10v1.StartExplainRequest_Text{Text: "x"},
	}); connect.CodeOf(err) != connect.CodeUnavailable {
		t.Errorf("a start while the daemon stops: %v", err)
	}
}
