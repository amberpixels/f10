package services

import (
	"reflect"
	"testing"
)

func TestParseLsof(t *testing.T) {
	t.Parallel()

	// lsof -nP -iTCP -sTCP:LISTEN -Fpcn: one process on two families, one on two ports
	out := "p812\ncnode\nf23\nn*:3967\nf24\nn[::1]:3967\np990\ncruby\nf9\nn127.0.0.1:3000\nf11\nn127.0.0.1:9100\n"

	ls := parseLsofListeners(out)

	fillDirs(ls, parseLsofDirs("p812\nfcwd\nn/code/app.FT-967\np990\nfcwd\nn/code/app\n"))
	parseProcs("  812   800   800\n  800     1   800\n  990     1   990\n junk\n").fill(ls)

	want := []Listener{
		{Port: 3967, PID: 812, Command: "node", Dir: "/code/app.FT-967", PGID: 800, Parents: []int{800}},
		{Port: 3000, PID: 990, Command: "ruby", Dir: "/code/app", PGID: 990},
		{Port: 9100, PID: 990, Command: "ruby", Dir: "/code/app", PGID: 990},
	}
	if !reflect.DeepEqual(ls, want) {
		t.Errorf("listeners =\n%+v\nwant\n%+v", ls, want)
	}
}

func TestParseSS(t *testing.T) {
	t.Parallel()

	out := `LISTEN 0      511          0.0.0.0:3967       0.0.0.0:*    users:(("node",pid=812,fd=23))
LISTEN 0      511             [::]:3967          [::]:*    users:(("node",pid=812,fd=24))
LISTEN 0      4096       127.0.0.1:5432       0.0.0.0:*
LISTEN 0      128        127.0.0.1:3000       0.0.0.0:*    users:(("puma",pid=990,fd=9),("puma",pid=991,fd=9))
`

	want := []Listener{
		{Port: 3967, PID: 812, Command: "node"},
		{Port: 3000, PID: 990, Command: "puma"},
		{Port: 3000, PID: 991, Command: "puma"},
	}
	if got := parseSS(out); !reflect.DeepEqual(got, want) {
		t.Errorf("listeners =\n%+v\nwant\n%+v", got, want)
	}
}

func TestWhoseAListenerIs(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	checkouts := []Checkout{{Path: root + "/app"}, {Path: root + "/app.FT-1", Task: "FT-1"}}

	run := Run{
		ID: "r", Service: "web", Task: "FT-1", Port: 3001, Checkout: root + "/app.FT-1",
		State: State{State: StateReady, PID: 100, PGID: 101},
		Live:  true,
	}

	listeners := []Listener{
		{Port: 3001, PID: 101, PGID: 101, Dir: root + "/app.FT-1"},                     // the run's, by its group
		{Port: 8080, PID: 300, PGID: 300, Parents: []int{250, 100}, Dir: "/elsewhere"}, // by descent
		{Port: 3001, PID: 400, PGID: 400, Dir: root + "/app.FT-1/web"},                 // by its port and folder
		{
			Port:    4000,
			PID:     500,
			PGID:    500,
			Command: "rails",
			Dir:     root + "/app.FT-1",
		}, // started outside, in the task's worktree
		{
			Port:    3000,
			PID:     600,
			PGID:    600,
			Command: "rails",
			Dir:     root + "/app",
		}, // started outside, in the main checkout
		{Port: 5432, PID: 700, PGID: 700, Dir: "/var/db"}, // nobody's
		{
			Port: 6000,
			PID:  800,
			PGID: 800,
			Dir:  root + "/application",
		}, // a folder that only shares a prefix
	}

	for i, want := range []bool{true, true, true, false, false, false, false} {
		if got := Owns(run, listeners[i]); got != want {
			t.Errorf("owns listener %d = %v; want %v", i, got, want)
		}
	}

	out := Outsiders(listeners, []Run{run}, checkouts)
	if len(out) != 2 || out[0].PID != 500 || out[0].Checkout.Task != "FT-1" || out[1].PID != 600 ||
		out[1].Checkout.Task != "" {
		t.Errorf("outsiders = %+v", out)
	}

	// a run that is not up owns nothing: its port's new holder is someone else's
	run.Live = false
	if Owns(run, listeners[0]) {
		t.Error("a stopped run owns a listener")
	}
}
