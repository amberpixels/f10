package api

import (
	"errors"
	"strings"
	"testing"

	"connectrpc.com/connect"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/internal/daypick"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/lookaround"
)

// pickRepos is a pick's sources over repos named by their checkout, each
// with its own project in the test ledger and its own saved board.
func pickRepos(t *testing.T, boards map[string][]lookaround.Row) (pickSources, map[string]daySources) {
	t.Helper()

	repos := map[string]daySources{}

	for checkout, rows := range boards {
		src, _ := daySrc(t, monday, rows...)
		src.place = ledger.Place{Project: "example.com/" + t.Name() + checkout}

		known := map[string]ledger.TaskRef{}
		src.refs = func(ids []string) map[string]ledger.TaskRef {
			out := map[string]ledger.TaskRef{}

			for _, id := range ids {
				if r, ok := known[id]; ok {
					out[id] = r
				}
			}

			return out
		}
		src.remember = func(refs ...ledger.TaskRef) {
			for _, r := range refs {
				known[r.ID] = r
			}
		}
		src.events = func() ([]ledger.Event, error) {
			return ledger.ReadEvents(t.Context(), ledger.Path(t.Context()),
				ledger.Filter{Project: src.place.Project, Kinds: []string{
					ledger.DayProposed, ledger.DayEdited, ledger.DayTaskMoved, ledger.DayTaskLanded,
				}})
		}

		repos[checkout] = src
	}

	return func(checkout string) (daySources, error) {
		src, ok := repos[checkout]
		if !ok {
			return daySources{}, connect.NewError(connect.CodeNotFound, errors.New("no such checkout"))
		}

		return src, nil
	}, repos
}

func pickTask(id, title, checkout, section string) *f10v1.PickTask {
	return &f10v1.PickTask{
		Task: &f10v1.TaskRef{Id: id, Title: title, Url: "https://example.com/" + id}, Checkout: checkout,
		Section: section, Why: "offered", Line: "- " + id + " " + title,
	}
}

func pickOffer(projects ...*f10v1.PickProject) *f10v1.Pick {
	return &f10v1.Pick{Report: "# Standup\n\n## Next\n" + daypick.NextMarker + "\n", Projects: projects}
}

func mustOffer(t *testing.T, srcOf pickSources, dir string, offer *f10v1.Pick) *f10v1.Pick {
	t.Helper()

	p, err := offered(srcOf, offer, "/w/session")
	if err != nil {
		t.Fatal(err)
	}

	if p, err = daypick.Open(dir, p, monday); err != nil {
		t.Fatal(err)
	}

	return p
}

func pageAnswer(id string, picked ...*f10v1.PickChoice) *f10v1.AnswerPickRequest {
	return &f10v1.AnswerPickRequest{Id: id, Picked: picked, Text: "the report", Way: f10v1.PickWay_PICK_WAY_PAGE}
}

func dayOf(t *testing.T, src daySources) *f10v1.Day {
	t.Helper()

	return mustDay(t, &dayService{}, src, src.today())
}

func TestOpenPickFillsTitlesRequestsAndTicks(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{
		"/w/shop": {dayRow("AB-1", "Board title", 11), dayRow("AB-2", "In the Day", 12), dayRow("AB-3", "Put off", 13)},
	})
	shop := repos["/w/shop"]

	// AB-2 is in today's Day, and AB-3 was put off to today on Friday
	friday := monday.AddDate(0, 0, -3)
	if _, err := propose(at(shop, friday), proposal("AB-3")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := move(at(shop, friday), &f10v1.MoveTaskRequest{Task: "AB-3", Reason: "late"}); err != nil {
		t.Fatal(err)
	}

	if _, err := propose(shop, proposal("AB-2")); err != nil {
		t.Fatal(err)
	}

	p, err := offered(srcOf, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-1", "Offer title", "/w/shop", daypick.Near),
		pickTask("AB-2", "In the Day", "/w/shop", daypick.Near),
		pickTask("AB-3", "Put off", "/w/shop", daypick.Near),
	}}), "/w/session")
	if err != nil {
		t.Fatal(err)
	}

	tasks := p.GetProjects()[0].GetTasks()

	if got := tasks[0]; got.GetTask().GetTitle() != "Board title" || got.GetPr().GetNumber() != 11 || got.GetTicked() {
		t.Errorf("AB-1 = %v", got)
	}

	if got := tasks[1]; !got.GetTicked() || got.GetFixed() {
		t.Errorf("a task in today's Day: ticked %v, fixed %v", got.GetTicked(), got.GetFixed())
	}

	if got := tasks[2]; !got.GetTicked() || !got.GetFixed() {
		t.Errorf("a task put off to today: ticked %v, fixed %v", got.GetTicked(), got.GetFixed())
	}

	if p.GetDate() != "2026-12-28" || p.GetZone() != "Europe/Berlin" || p.GetCheckout() != "/w/session" {
		t.Errorf("pick is for %s %s from %s", p.GetDate(), p.GetZone(), p.GetCheckout())
	}
}

func TestOpenPickRefusals(t *testing.T) {
	srcOf, _ := pickRepos(t, map[string][]lookaround.Row{"/w/shop": {dayRow("AB-1", "First", 11)}})
	one := func(task *f10v1.PickTask) *f10v1.Pick {
		return pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{task}})
	}

	noMarker := one(pickTask("AB-1", "First", "/w/shop", daypick.Near))
	noMarker.Report = "# Standup"

	for name, c := range map[string]struct {
		offer *f10v1.Pick
		want  string
	}{
		"a malformed id":     {one(pickTask("../AB 1", "First", "/w/shop", daypick.Near)), "is not a task id"},
		"no title":           {one(pickTask("AB-9", " ", "/w/shop", daypick.Near)), "by its title"},
		"an unknown section": {one(pickTask("AB-1", "First", "/w/shop", "soon")), "section is"},
		"an unknown repo":    {one(pickTask("AB-1", "First", "/w/nowhere", daypick.Near)), "checkout /w/nowhere"},
		"no checkout":        {one(pickTask("AB-1", "First", "", daypick.Near)), "names the checkout"},
		"no Next marker":     {noMarker, "marks its Next section"},
		"no project":         {pickOffer(), "at least one project"},
		"a task twice": {pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
			pickTask("AB-1", "First", "/w/shop", daypick.Near), pickTask("ab-1", "First", "/w/shop", daypick.Start),
		}}), "offered twice"},
		"a project twice": {pickOffer(
			&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{pickTask("AB-1", "First", "/w/shop", daypick.Near)}},
			&f10v1.PickProject{Name: "shop"},
		), "needs a name"},
	} {
		if _, err := offered(srcOf, c.offer, "/w/session"); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want it to say %q", name, err, c.want)
		}
	}
}

// One tick adds one task to the Day as the person's own, and a task the
// Day already holds gets no second row.
func TestAnswerPickAddsTheTicksToTheDay(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{
		"/w/shop": {dayRow("AB-1", "First", 11), dayRow("AB-2", "Second", 12), dayRow("AB-3", "Third", 0)},
	})
	shop, dir := repos["/w/shop"], t.TempDir()

	if _, err := propose(shop, proposal("AB-2")); err != nil {
		t.Fatal(err)
	}

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-1", "First", "/w/shop", daypick.Near),
		pickTask("AB-2", "Second", "/w/shop", daypick.Near),
		pickTask("AB-3", "Third", "/w/shop", daypick.Start),
	}}))

	got, won, err := answerPick(srcOf, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-3", "AB-2"}}), monday)
	if err != nil || !won {
		t.Fatalf("answer: won %v, %v", won, err)
	}

	if ids := strings.Join(got.GetAnswer().GetPicked()[0].GetTasks(), " "); ids != "AB-2 AB-3" {
		t.Errorf("picked = %q, want the offer's order", ids)
	}

	d := dayOf(t, shop)
	if dayIDs(d) != "AB-2 AB-3" {
		t.Errorf("the Day holds %q", dayIDs(d))
	}

	if yours := d.GetTasks()[1].GetYours(); len(yours) != 1 || yours[0] != "added" {
		t.Errorf("AB-3 is marked %v, want added", yours)
	}

	events, _ := shop.events()

	edits := 0

	for _, e := range events {
		if e.Kind == ledger.DayEdited {
			edits++
		}
	}

	if edits != 1 {
		t.Errorf("%d rows added, want one: AB-2 was in the Day already", edits)
	}

	// a later proposal that leaves the ticked task out does not drop it
	if _, err := propose(shop, proposal("AB-1")); err != nil {
		t.Fatal(err)
	}

	if ids := dayIDs(dayOf(t, shop)); !strings.Contains(ids, "AB-3") {
		t.Errorf("after a proposal without it, the Day holds %q", ids)
	}
}

// A tick made before any proposal stays in under the proposal that follows.
func TestAnAddBeforeAnyProposalStays(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{
		"/w/shop": {dayRow("AB-1", "First", 11), dayRow("AB-2", "Second", 12)},
	})
	shop, dir := repos["/w/shop"], t.TempDir()

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-1", "First", "/w/shop", daypick.Near),
	}}))

	if _, _, err := answerPick(srcOf, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-1"}}), monday); err != nil {
		t.Fatal(err)
	}

	if _, err := propose(shop, proposal("AB-2")); err != nil {
		t.Fatal(err)
	}

	if ids := dayIDs(dayOf(t, shop)); !strings.Contains(ids, "AB-1") || !strings.Contains(ids, "AB-2") {
		t.Errorf("the Day holds %q", ids)
	}
}

// The second answer gets the first, and writes nothing to the Day.
func TestTheSecondAnswerGetsTheFirst(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{
		"/w/shop": {dayRow("AB-1", "First", 11), dayRow("AB-2", "Second", 12)},
	})
	shop, dir := repos["/w/shop"], t.TempDir()

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-1", "First", "/w/shop", daypick.Near), pickTask("AB-2", "Second", "/w/shop", daypick.Near),
	}}))

	if _, won, err := answerPick(srcOf, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-1"}}), monday); err != nil || !won {
		t.Fatalf("the first answer: won %v, %v", won, err)
	}

	chat := &f10v1.AnswerPickRequest{
		Id: p.GetId(), Text: "from the chat", Way: f10v1.PickWay_PICK_WAY_CHAT,
		Picked: []*f10v1.PickChoice{{Project: "shop", Tasks: []string{"AB-2"}}},
	}

	got, won, err := answerPick(srcOf, dir, chat, monday)
	if err != nil || won {
		t.Fatalf("the second answer: won %v, %v", won, err)
	}

	if a := got.GetAnswer(); a.GetWay() != f10v1.PickWay_PICK_WAY_PAGE || a.GetText() != "the report" {
		t.Errorf("the loser was told %v", a)
	}

	if ids := dayIDs(dayOf(t, shop)); ids != "AB-1" {
		t.Errorf("the Day holds %q, want the winner's tick alone", ids)
	}
}

func TestAnswerPickRefusals(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{"/w/shop": {dayRow("AB-1", "First", 11)}})
	shop, dir := repos["/w/shop"], t.TempDir()

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-1", "First", "/w/shop", daypick.Near),
	}}))

	for name, m := range map[string]*f10v1.AnswerPickRequest{
		"a task not offered":    pageAnswer(p.GetId(), &f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-7"}}),
		"a project not offered": pageAnswer(p.GetId(), &f10v1.PickChoice{Project: "blog", Tasks: []string{"AB-1"}}),
		"no way in":             {Id: p.GetId()},
		"no such pick":          pageAnswer("20260101T000000-none"),
	} {
		if _, _, err := answerPick(srcOf, dir, m, monday); err == nil {
			t.Errorf("%s was taken", name)
		}
	}

	// a refused answer claims nothing
	if got, _ := daypick.Get(dir, p.GetId(), monday); got.GetState() != f10v1.PickState_PICK_STATE_OPEN {
		t.Errorf("the pick is %v after refused answers", got.GetState())
	}

	if _, err := daypick.Cancel(dir, p.GetId()); err != nil {
		t.Fatal(err)
	}

	_, _, err := answerPick(srcOf, dir, pageAnswer(p.GetId()), monday)
	if connect.CodeOf(err) != connect.CodeFailedPrecondition {
		t.Errorf("an answer to a cancelled pick: %v", err)
	}

	if ids := dayIDs(dayOf(t, shop)); ids != "" {
		t.Errorf("the Day holds %q", ids)
	}
}

// A project with two repos: a task goes to the Day of the repo the offer
// names for it, and two projects each get their own.
func TestAnAnswerWritesToEachReposOwnDay(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{
		"/w/shop":     {dayRow("AB-1", "No request yet", 0)},
		"/w/shop-web": {dayRow("AB-2", "Request in the second repo", 21)},
		"/w/blog":     {dayRow("CD-1", "Another tracker", 31)},
	})
	dir := t.TempDir()

	p := mustOffer(t, srcOf, dir, pickOffer(
		&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
			pickTask("AB-1", "No request yet", "/w/shop", daypick.Start),
			pickTask("AB-2", "Request in the second repo", "/w/shop-web", daypick.Near),
		}},
		&f10v1.PickProject{Name: "blog", Tasks: []*f10v1.PickTask{
			pickTask("CD-1", "Another tracker", "/w/blog", daypick.Near),
		}},
	))

	if pr := p.GetProjects()[0].GetTasks()[1].GetPr().GetNumber(); pr != 21 {
		t.Errorf("AB-2's request = %d, want the second repo's", pr)
	}

	got, won, err := answerPick(srcOf, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-1", "AB-2"}},
		&f10v1.PickChoice{Project: "blog", Tasks: []string{"CD-1"}},
	), monday)
	if err != nil || !won || len(got.GetAnswer().GetFailed()) > 0 {
		t.Fatalf("answer: won %v, failed %v, %v", won, got.GetAnswer().GetFailed(), err)
	}

	for checkout, want := range map[string]string{"/w/shop": "AB-1", "/w/shop-web": "AB-2", "/w/blog": "CD-1"} {
		if ids := dayIDs(dayOf(t, repos[checkout])); ids != want {
			t.Errorf("%s's Day holds %q, want %q", checkout, ids, want)
		}
	}
}

// A candidate no source on this machine knows opens, is ticked and lands
// in the Day by the title the offer gave.
func TestACandidateTheLedgerNeverSaw(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{"/w/shop": {dayRow("AB-1", "First", 11)}})
	shop, dir := repos["/w/shop"], t.TempDir()

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-40", "From the tracker alone", "/w/shop", daypick.Start),
	}}))

	got, won, err := answerPick(srcOf, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-40"}}), monday)
	if err != nil || !won || len(got.GetAnswer().GetFailed()) > 0 {
		t.Fatalf("answer: won %v, failed %v, %v", won, got.GetAnswer().GetFailed(), err)
	}

	d := dayOf(t, shop)
	if len(d.GetTasks()) != 1 || d.GetTasks()[0].GetTask().GetTitle() != "From the tracker alone" {
		t.Errorf("the Day holds %v", d.GetTasks())
	}
}

// A candidate whose board row has a key and no task, and which the ledger
// never saw, still lands in the Day by the title the offer gave.
func TestACandidateTheBoardKeepsOnlyByKey(t *testing.T) {
	row := dayRow("AB-7", "", 17)
	row.Task = nil

	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{"/w/shop": {row}})
	shop, dir := repos["/w/shop"], t.TempDir()

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-7", "Merged and closed", "/w/shop", daypick.Near),
	}}))

	got, won, err := answerPick(srcOf, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-7"}}), monday)
	if err != nil || !won || len(got.GetAnswer().GetFailed()) > 0 {
		t.Fatalf("answer: won %v, failed %v, %v", won, got.GetAnswer().GetFailed(), err)
	}

	d := dayOf(t, shop)
	if len(d.GetTasks()) != 1 || d.GetTasks()[0].GetTask().GetTitle() != "Merged and closed" ||
		d.GetTasks()[0].GetPr().GetNumber() != 17 {
		t.Errorf("the Day holds %v", d.GetTasks())
	}
}

// A fixed tick counts whatever the answer names, and a Day that refuses a
// task is named on the answer, which still stands.
func TestFixedTicksAndARefusedAdd(t *testing.T) {
	srcOf, repos := pickRepos(t, map[string][]lookaround.Row{
		"/w/shop": {dayRow("AB-1", "First", 11), dayRow("AB-3", "Put off", 13)},
	})
	shop, dir := repos["/w/shop"], t.TempDir()

	friday := monday.AddDate(0, 0, -3)
	if _, err := propose(at(shop, friday), proposal("AB-3")); err != nil {
		t.Fatal(err)
	}

	if _, _, err := move(at(shop, friday), &f10v1.MoveTaskRequest{Task: "AB-3"}); err != nil {
		t.Fatal(err)
	}

	p := mustOffer(t, srcOf, dir, pickOffer(&f10v1.PickProject{Name: "shop", Tasks: []*f10v1.PickTask{
		pickTask("AB-3", "Put off", "/w/shop", daypick.Near), pickTask("AB-1", "First", "/w/shop", daypick.Near),
	}}))

	// answered a day late: the pick's Day is past and takes no change
	late := func(checkout string) (daySources, error) {
		src, err := srcOf(checkout)

		return at(src, monday.AddDate(0, 0, 1)), err
	}

	got, won, err := answerPick(late, dir, pageAnswer(p.GetId(),
		&f10v1.PickChoice{Project: "shop", Tasks: []string{"AB-1"}}), monday.AddDate(0, 0, 1))
	if err != nil || !won {
		t.Fatalf("answer: won %v, %v", won, err)
	}

	if ids := strings.Join(got.GetAnswer().GetPicked()[0].GetTasks(), " "); ids != "AB-3 AB-1" {
		t.Errorf("picked = %q, want the fixed task with the tick", ids)
	}

	failed := got.GetAnswer().GetFailed()
	if len(failed) != 1 || !strings.Contains(failed[0], "shop AB-1") {
		t.Errorf("failed = %v", failed)
	}

	stored, _ := daypick.Get(dir, p.GetId(), monday)
	if len(stored.GetAnswer().GetFailed()) != 1 {
		t.Errorf("the stored answer names %v", stored.GetAnswer().GetFailed())
	}
}
