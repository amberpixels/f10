package api

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/types/known/timestamppb"

	f10v1 "github.com/amberpixels/f10/cli/gen/f10/v1"
	"github.com/amberpixels/f10/cli/gen/f10/v1/f10v1connect"
	"github.com/amberpixels/f10/cli/internal/daemon"
	"github.com/amberpixels/f10/cli/internal/ledger"
	"github.com/amberpixels/f10/cli/internal/records"
	"github.com/amberpixels/f10/cli/internal/target"
	"github.com/amberpixels/f10/cli/internal/taskfiles"
	"github.com/amberpixels/f10/cli/internal/taskid"
	"github.com/amberpixels/f10/cli/internal/tasksource"
	"github.com/amberpixels/f10/cli/internal/tasktitle"
)

const (
	defaultBrowsed = 50
	maxNotes       = 100
	// planHead is how much of a plan is read for its heading
	planHead = 4 << 10
	// otherKinds is the filter for every kind without one of its own
	otherKinds = "other"
)

// ownFilter are the kinds with a filter of their own. A kind added to the
// registry is in otherKinds until it is named here.
var ownFilter = []string{
	taskfiles.Demo, taskfiles.Plan, taskfiles.Findings, string(records.Explain), string(records.Audit),
}

// inFilter reports whether a kind is in a request's filter.
func inFilter(filter, kind string) bool {
	return filter == "" || filter == kind || filter == otherKinds && !slices.Contains(ownFilter, kind)
}

// isRecord reports a kind kept outside the tasks' files.
func isRecord(kind string) bool { return slices.Contains(records.Kinds, records.Kind(kind)) }

// mayOpen reports whether the caller may make the call that opens a file of
// a kind. Whoever may not is not told of the file either.
func mayOpen(ctx context.Context) func(kind string) bool {
	caller, remote := daemon.CallerOf(ctx)

	return func(kind string) bool {
		opens := f10v1connect.ArtifactServiceGetArtifactProcedure
		if isRecord(kind) {
			opens = f10v1connect.RecordServiceGetRecordProcedure
		}

		return !remote || slices.Contains(caller.Procedures, opens)
	}
}

func (s *artifactService) BrowseArtifacts(
	ctx context.Context,
	req *connect.Request[f10v1.BrowseArtifactsRequest],
) (*connect.Response[f10v1.BrowseArtifactsResponse], error) {
	m := req.Msg

	if f := m.GetFilter(); f != "" && f != otherKinds && !slices.Contains(ownFilter, f) {
		return nil, invalid(fmt.Sprintf("filter %q is none of %s and %s", f, strings.Join(ownFilter, ", "), otherKinds))
	}

	if m.GetLimit() < 0 {
		return nil, invalid("limit is a number of files, 0 for the default")
	}

	t, err := projectTarget(ctx, s.sup, m.GetProject(), "artifacts")
	if err != nil {
		return nil, err
	}

	may := mayOpen(ctx)
	shown := func(kind string) bool { return inFilter(m.GetFilter(), kind) && may(kind) }

	rows, err := s.browse(ctx, t, shown)
	if err != nil {
		return nil, err
	}

	words := strings.Fields(strings.ToLower(m.GetQuery()))
	rows = slices.DeleteFunc(rows, func(r *f10v1.BrowsedArtifact) bool {
		text := strings.ToLower(strings.Join([]string{
			r.GetTitle(), r.GetTask().GetId(), r.GetLabel(), r.GetKey().GetKindName(),
		}, "\n"))

		return slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
	})

	total := len(rows)
	rows = rows[:min(total, cmp.Or(int(m.GetLimit()), defaultBrowsed))]

	return connect.NewResponse(&f10v1.BrowseArtifactsResponse{
		Artifacts: rows, Total: int32(total), //nolint:gosec // a count of files
	}), nil
}

// browse is the project's files of the kinds shown, newest first.
func (s *artifactService) browse(
	ctx context.Context, t *target.Target, shown func(kind string) bool,
) ([]*f10v1.BrowsedArtifact, error) {
	root := t.Layout.StorageRoot

	var files []*taskfiles.File
	if slices.ContainsFunc(s.kinds, func(k taskfiles.Kind) bool { return shown(k.Word) }) {
		files = s.kinds.Everything(root)
	}

	var recs []records.Record

	for _, kind := range records.Kinds {
		if !shown(string(kind)) {
			continue
		}

		got, err := records.List(root, records.Filter{Kind: kind, Latest: true, Heads: true})
		if err != nil {
			return nil, err
		}

		recs = append(recs, got...)
	}

	tasks := taskRefs(ctx, t, files, recs)
	rows := make([]*f10v1.BrowsedArtifact, 0, len(files)+len(recs))

	for _, f := range files {
		if !shown(f.Kind) {
			continue
		}

		task := tasks[strings.ToLower(f.Key)]

		title := task.GetTitle()
		if task == nil {
			title = f.Key
		}

		rows = append(rows, &f10v1.BrowsedArtifact{
			Key:   &f10v1.ArtifactKey{KindName: f.Kind, KeptAs: f.Key, Name: f.Name},
			Label: f.Label, Title: title, Task: task, Written: timestamppb.New(f.Modified),
		})
	}

	for _, r := range recs {
		label := "Explain"
		if r.Kind == records.Audit {
			label = "Audit"
		}

		rows = append(rows, &f10v1.BrowsedArtifact{
			Key:   &f10v1.ArtifactKey{KindName: string(r.Kind), Name: r.Name},
			Label: label, Title: tasktitle.Clean(r.Subject, r.Task), Task: tasks[strings.ToLower(r.Task)],
			Written: timestamppb.New(r.Written), Asked: r.Explain.Asked,
		})
	}

	slices.SortFunc(rows, func(a, b *f10v1.BrowsedArtifact) int {
		return cmp.Or(
			b.GetWritten().AsTime().Compare(a.GetWritten().AsTime()),
			cmp.Compare(a.GetKey().GetKeptAs(), b.GetKey().GetKeptAs()),
			cmp.Compare(a.GetKey().GetKindName(), b.GetKey().GetKindName()),
			cmp.Compare(b.GetKey().GetName(), a.GetKey().GetName()),
		)
	})

	return rows, nil
}

// isTask reports a file's key that is a task's id as the project writes it,
// a task kept only on this machine included.
func isTask(t *target.Target, key string) bool {
	if named, ok := t.Named(key); ok && strings.EqualFold(named.ID, key) {
		return true
	}

	// a project with no prefix of its own says nothing of any id
	return t.Effective.IDPrefix == "" && taskid.IsWord(key)
}

// known reports a key that is some task's id: by its form, or because this
// machine has read a task of that id.
func known(ctx context.Context, t *target.Target, key string) bool {
	return isTask(t, key) || len(ledger.LookupRefs(ctx, ledger.Where(ctx, repoOf(t)).Project, []string{key})) > 0
}

// taskRefs is the task of each file and record, by its id in lower case. A
// key that is no task's has none. Only this machine is asked: the saved
// board, the ledger, the store of local tasks, then the heading of a plan.
func taskRefs(
	ctx context.Context, t *target.Target, files []*taskfiles.File, recs []records.Record,
) map[string]*f10v1.TaskRef {
	ids := map[string]string{}
	plans := map[string]string{}

	for _, f := range files {
		ids[strings.ToLower(f.Key)] = f.Key

		if f.Kind == taskfiles.Plan && !f.Earlier {
			plans[strings.ToLower(f.Key)] = f.Path
		}
	}

	for _, r := range recs {
		if r.Task != "" {
			ids[strings.ToLower(r.Task)] = r.Task
		}
	}

	out := map[string]*f10v1.TaskRef{}
	if len(ids) == 0 {
		return out
	}

	saved, _ := savedBoard(ctx, t)
	for _, r := range saved.Rows {
		if r.Task != nil && ids[strings.ToLower(r.Task.ID)] != "" {
			out[strings.ToLower(r.Task.ID)] = boardTaskOf(r.Task).GetRef()
		}
	}

	var missing []string

	for key, id := range ids {
		if out[key].GetTitle() == "" {
			missing = append(missing, id)
		}
	}

	refs := ledger.LookupRefs(ctx, ledger.Where(ctx, repoOf(t)).Project, missing)
	local := tasksource.TransientSource(t)

	for _, id := range missing {
		key := strings.ToLower(id)
		if r, ok := refs[id]; ok {
			out[key] = &f10v1.TaskRef{Id: r.ID, Title: r.Title, Url: r.URL, ApiUrl: r.APIURL}

			continue
		}

		named, ok := t.Named(id)
		if !isTask(t, id) {
			continue
		}

		ref := &f10v1.TaskRef{Id: id}

		if ok && named.Transient() {
			if r, err := local.Ref(ctx, named); err == nil {
				ref.Title = r.Title
			}
		}

		if ref.GetTitle() == "" && plans[key] != "" {
			ref.Title = planTitle(plans[key], id)
		}

		out[key] = ref
	}

	return out
}

// planTitle is a task's title as the heading of its plan gives it.
func planTitle(path, id string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()

	head, err := io.ReadAll(io.LimitReader(f, planHead))
	if err != nil {
		return ""
	}

	for line := range strings.SplitSeq(string(head), "\n") {
		if title, ok := strings.CutPrefix(line, "# "); ok {
			if clean := tasktitle.Clean(title, id); clean != title {
				// a heading may also part the two with a dash
				return strings.TrimLeft(clean, "- ")
			}

			return title
		}
	}

	return ""
}

// A noteCache keeps what a file's text said for as long as the file stays as
// it was. An entry is a few words, so none is ever dropped.
type noteCache struct {
	mu   sync.Mutex
	kept map[string]keptNote
}

type keptNote struct {
	size     int64
	modified time.Time
	text     string
	tone     taskfiles.Tone
}

// of is the note of the file at path, read once for each time it changed.
func (c *noteCache) of(
	path string, size int64, modified time.Time, read func() (string, taskfiles.Tone),
) (string, taskfiles.Tone) {
	c.mu.Lock()
	got, ok := c.kept[path]
	c.mu.Unlock()

	if ok && got.size == size && got.modified.Equal(modified) {
		return got.text, got.tone
	}

	text, tone := read()

	c.mu.Lock()
	defer c.mu.Unlock()

	if c.kept == nil {
		c.kept = map[string]keptNote{}
	}

	c.kept[path] = keptNote{size: size, modified: modified, text: text, tone: tone}

	return text, tone
}

func (s *artifactService) GetArtifactNotes(
	ctx context.Context,
	req *connect.Request[f10v1.GetArtifactNotesRequest],
) (*connect.Response[f10v1.GetArtifactNotesResponse], error) {
	if n := len(req.Msg.GetArtifacts()); n > maxNotes {
		return nil, invalid(fmt.Sprintf("%d files were named, over the %d a call answers", n, maxNotes))
	}

	t, err := projectTarget(ctx, s.sup, req.Msg.GetProject(), "artifacts")
	if err != nil {
		return nil, err
	}

	may := mayOpen(ctx)
	out := &f10v1.GetArtifactNotesResponse{}

	var (
		keys  []string
		kinds []records.Kind
	)

	wanted := map[artifactID]bool{}

	for _, k := range req.Msg.GetArtifacts() {
		switch {
		case !may(k.GetKindName()):
			continue
		case isRecord(k.GetKindName()):
			if kind := records.Kind(k.GetKindName()); !slices.Contains(kinds, kind) {
				kinds = append(kinds, kind)
			}
		case !taskfiles.IsKey(k.GetKeptAs()):
			continue
		case !slices.Contains(keys, k.GetKeptAs()):
			keys = append(keys, k.GetKeptAs())
		}

		wanted[artifactID{k.GetKindName(), k.GetKeptAs(), k.GetName()}] = true
	}

	add := func(id artifactID, text string, tone taskfiles.Tone) {
		if text != "" {
			out.Notes = append(out.Notes, &f10v1.ArtifactNote{
				Key:  &f10v1.ArtifactKey{KindName: id.kind, KeptAs: id.key, Name: id.name},
				Text: text, Tone: toneOf(tone),
			})
		}
	}

	// a name is matched with what is listed, so none reaches outside the root
	for _, f := range s.kinds.Of(t.Layout.StorageRoot, keys...) {
		id := artifactID{f.Kind, f.Key, f.Name}
		if !wanted[id] {
			continue
		}

		text, tone := s.notes.of(f.Path, f.Size, f.Modified, func() (string, taskfiles.Tone) {
			facts := f.Facts()

			return facts.Note, facts.Tone
		})
		add(id, text, tone)
	}

	for _, kind := range kinds {
		// what cannot be read has no note, and the list stands without one
		recs, _ := records.List(t.Layout.StorageRoot, records.Filter{Kind: kind, Heads: true})
		recs = slices.DeleteFunc(recs, func(r records.Record) bool {
			return !wanted[artifactID{string(kind), "", r.Name}]
		})

		s.recordNotes(ctx, t, recs, func(r records.Record, text string, tone taskfiles.Tone) {
			add(artifactID{string(kind), "", r.Name}, text, tone)
		})
	}

	return connect.NewResponse(out), nil
}

// artifactID is an ArtifactKey as a map's key.
type artifactID struct{ kind, key, name string }

// recordNotes gives add the note of each record. An explain's turns on the
// branches, so it is asked of git each time.
func (s *artifactService) recordNotes(
	ctx context.Context, t *target.Target, recs []records.Record,
	add func(records.Record, string, taskfiles.Tone),
) {
	if len(recs) == 0 {
		return
	}

	if recs[0].Kind == records.Explain {
		mover := records.NewMover(ctx, repoOf(t))
		for _, r := range recs {
			add(r, records.Note(r, mover.Of(ctx, r)), taskfiles.Careful)
		}

		return
	}

	root := t.Layout.StorageRoot

	for _, r := range recs {
		text, tone := s.notes.of(root.Path()+"\n"+r.Name, r.Size, r.Modified, func() (string, taskfiles.Tone) {
			whole, _, err := records.Open(root, r.Kind, r.Name)
			if err != nil {
				return "", ""
			}

			return records.Note(whole, records.Moved{}), ""
		})
		add(r, text, tone)
	}
}

func toneOf(t taskfiles.Tone) f10v1.ArtifactTone {
	switch t {
	case taskfiles.Good:
		return f10v1.ArtifactTone_ARTIFACT_TONE_GOOD
	case taskfiles.Careful:
		return f10v1.ArtifactTone_ARTIFACT_TONE_CAREFUL
	case taskfiles.Bad:
		return f10v1.ArtifactTone_ARTIFACT_TONE_BAD
	}

	return f10v1.ArtifactTone_ARTIFACT_TONE_UNSPECIFIED
}
