package ledger

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/amberpixels/r3"
	r3sqlite3 "github.com/amberpixels/r3/drivers/sqlite3"

	"github.com/amberpixels/f10/cli/internal/textx"
)

// A TaskRef is a task's title and url as f10 last read them from the
// tracker. Unlike an event it is overwritten by the next read: a renamed
// task stays stale until f10 reads it again.
type TaskRef struct {
	Key     string    `db:"id,pk"             json:"-"`
	Project string    `db:"project,immutable" json:"project"`
	ID      string    `db:"task,immutable"    json:"id"`
	Title   string    `db:"title"             json:"title"`
	URL     string    `db:"url"               json:"url"`
	SeenAt  time.Time `db:"seen_at"           json:"seen_at"`

	// APIURL is the address the tracker's API takes, where it differs from
	// the url a person opens; "" when the driver gives none.
	APIURL string `db:"api_url" json:"api_url,omitempty"`

	// Closed is read fresh on every lookup, never stored: a cached state
	// would keep a reopened task closed until the next tracker read.
	Closed bool `db:"-" json:"closed,omitempty"`
}

func (TaskRef) TableName() string { return "task_refs" }

func refKey(project, id string) string { return project + " " + id }

func (l *Ledger) refs() *r3sqlite3.Sqlite3CRUD[TaskRef, string] {
	cfg := r3.DefaultConfig()
	cfg.Defaults.Unpaginated = true

	return r3sqlite3.NewSqlite3CRUD[TaskRef, string](l.db, r3.WithConfig(cfg))
}

// Remember writes refs for project, each replacing the row for its id. A ref
// with no title is skipped: it would only hide a later lookup's miss. One
// with no url or api url keeps the stored one, since some reads give a
// title alone and most rows carry no api url.
func (l *Ledger) Remember(ctx context.Context, project string, refs ...TaskRef) error {
	repo := l.refs()
	now := time.Now().UTC()

	var bare []string

	for _, r := range refs {
		if r.URL == "" || r.APIURL == "" {
			bare = append(bare, r.ID)
		}
	}

	stored, err := l.Refs(ctx, project, bare)
	if err != nil {
		return err
	}

	for _, r := range refs {
		if r.URL == "" {
			r.URL = stored[r.ID].URL
		}

		if r.APIURL == "" {
			r.APIURL = stored[r.ID].APIURL
		}

		if r.ID == "" || r.Title == "" {
			continue
		}

		r.Project, r.Key = project, refKey(project, r.ID)
		if r.SeenAt.IsZero() {
			r.SeenAt = now
		}

		if _, err := repo.Upsert(ctx, r); err != nil {
			return fmt.Errorf("ledger: %w", err)
		}
	}

	return nil
}

// Refs is the rows project holds for ids, by id; an id never read is absent.
func (l *Ledger) Refs(ctx context.Context, project string, ids []string) (map[string]TaskRef, error) {
	keys := make([]string, 0, len(ids))
	for _, id := range ids {
		keys = append(keys, refKey(project, id))
	}

	rows, _, err := l.refs().List(ctx, r3.Query{
		Filters:    r3.Filters{r3.In("id", keys)},
		Pagination: r3.Unpaginated(),
	})
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	out := make(map[string]TaskRef, len(rows))
	for _, r := range rows {
		out[r.ID] = r
	}

	return out, nil
}

// RememberRefs opens the ledger at Path, writes refs and closes it. Like
// Record it never fails its caller, but a ref that cannot be written is
// dropped rather than spooled: the next read of the task rebuilds it.
func RememberRefs(ctx context.Context, project string, refs ...TaskRef) {
	if project == "" || len(refs) == 0 {
		return
	}

	path := Path(ctx)
	if path == "" {
		return
	}

	l, err := Open(ctx, path, BusySync, false)
	if err != nil {
		return
	}

	defer l.Close()

	_ = l.Remember(ctx, project, refs...)
}

// LookupRefs reads project's rows for ids without writing anything: refs
// are written directly, never spooled, so no replay is needed. A missing
// database, or one no run has migrated to hold refs yet, knows none.
func LookupRefs(ctx context.Context, project string, ids []string) map[string]TaskRef {
	l, err := OpenRead(ctx, Path(ctx))
	if err != nil {
		return nil
	}

	defer l.Close()

	refs, err := l.Refs(ctx, project, ids)
	if err != nil {
		return nil
	}

	return refs
}

// FindRefs is the rows project holds whose id and title together have every
// word of query, at most limit: the task query is the id of, then ids that
// start with it, then the rest, each the one seen most recently first. Filtered
// here and not in SQL, since a project's rows are few.
func (l *Ledger) FindRefs(ctx context.Context, project, query string, limit int) ([]TaskRef, error) {
	rows, _, err := l.refs().List(ctx, r3.Query{
		Filters:    r3.Filters{r3.Eq("project", project)},
		Pagination: r3.Unpaginated(),
	})
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	out := slices.DeleteFunc(rows, func(r TaskRef) bool { return !textx.HasWords(r.ID+"\n"+r.Title, query) })

	slices.SortStableFunc(out, func(a, b TaskRef) int {
		return cmp.Or(cmp.Compare(refRank(a.ID, query), refRank(b.ID, query)), b.SeenAt.Compare(a.SeenAt))
	})

	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}

	return out, nil
}

// refRank is 0 when query is the id, 1 when the id starts with it and 2
// otherwise. The number alone, `12` of ABC-12, counts as the id.
func refRank(id, query string) int {
	id, query = strings.ToLower(id), strings.ToLower(strings.TrimSpace(query))
	number := id[strings.LastIndexByte(id, '-')+1:]

	switch {
	case query == "":
		return 2
	case id == query || number == query:
		return 0
	case strings.HasPrefix(id, query) || strings.HasPrefix(number, query):
		return 1
	default:
		return 2
	}
}

// SearchRefs is FindRefs on the ledger at Path, read without a write. A
// missing database knows none.
func SearchRefs(ctx context.Context, project, query string, limit int) []TaskRef {
	l, err := OpenRead(ctx, Path(ctx))
	if err != nil {
		return nil
	}

	defer l.Close()

	refs, err := l.FindRefs(ctx, project, query, limit)
	if err != nil {
		return nil
	}

	return refs
}
