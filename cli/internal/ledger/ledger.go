// Package ledger is f10's local record of what runs did: an append-only
// events table in ~/.f10/f10.db, outside every repo so stealth is unaffected,
// and task_refs, overwritten in place. A write never fails its caller: rows
// go to a spool beside the database, replayed in by the next opener.
package ledger

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amberpixels/r3"
	r3sqlite3 "github.com/amberpixels/r3/drivers/sqlite3"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite" // the cgo-free database/sql driver, registered as "sqlite"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/storage"
)

// PathEnv overrides the database's path; the spool and machine id live
// beside it, so a test pointing it at a temp dir touches nothing else.
const PathEnv = "F10_LEDGER"

// Busy timeouts: under the 5s hook timeout for async writers, so a contended
// write spools instead of the hook being killed; short for a synchronous
// hook, so a busy ledger never delays a skill's start.
const (
	BusyAsync = 3 * time.Second
	BusySync  = 200 * time.Millisecond
)

// Sources: what the hook saw, what an artifact holds, what the model said.
const (
	Observed = "observed"
	Artifact = "artifact"
	Claimed  = "claimed"
)

type payloadCol = r3.JSONColumn[Payload]

func col(p Payload) payloadCol { return r3.NewJSONColumn(p) }

// Event is one row. Every column but the id is immutable, so r3 has no update
// path for it and an upsert of a known id does nothing: the table only grows.
type Event struct {
	ID           string     `db:"id,pk"                   json:"id"`
	Machine      string     `db:"machine,immutable"       json:"machine"`
	At           time.Time  `db:"at,immutable"            json:"at"`
	Project      string     `db:"project,immutable"       json:"project"`
	ProjectLocal bool       `db:"project_local,immutable" json:"project_local"`
	Checkout     string     `db:"checkout,immutable"      json:"checkout"`
	Branch       string     `db:"branch,immutable"        json:"branch"`
	Session      string     `db:"session,immutable"       json:"session"`
	Task         string     `db:"task,immutable"          json:"task"`
	Kind         string     `db:"kind,immutable"          json:"kind"`
	Source       string     `db:"source,immutable"        json:"source"`
	Payload      payloadCol `db:"payload,immutable"       json:"payload"`

	// generated from the payload (hotkeys.go): filtered on, never written
	PPath    *string `db:"p_path,readonly"    json:"-"`
	PRound   *string `db:"p_round,readonly"   json:"-"`
	PFinding *string `db:"p_finding,readonly" json:"-"`
}

func (Event) TableName() string { return "events" }

// FinishedTask is the task a task_finished row names, as typed: finish's
// first non-flag argument, else the row's task, which the observer takes from
// the session's run and so names another task when finish ran from elsewhere.
func (e Event) FinishedTask() string {
	p, _ := Decode[*TaskFinishedPayload](e)
	args := p.GetArgs()

	for i := 0; i < len(args); i++ {
		s := args[i]

		switch {
		case s == "--close" || s == "-close":
			i++ // its value names the riders to close, not the task
		case s != "" && !strings.HasPrefix(s, "-"):
			return s
		}
	}

	return e.Task
}

//go:embed migrations/*.sql
var migrations embed.FS

// Path is the database file of ctx's edition.
func Path(ctx context.Context) string { return PathOf(edition.From(ctx)) }

// PathOf is e's database file, <edition>.db in the user's f10 dir, so f10's
// stays f10.db. The dir is ~/.f10, or F10_USER_DIR. F10_LEDGER overrides
// the file for every edition.
func PathOf(e edition.Edition) string {
	if p := os.Getenv(PathEnv); p != "" {
		return p
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(storage.UserDir(home), e.Name()+".db")
}

// A Ledger is an open database.
type Ledger struct {
	db   *sql.DB
	repo *r3sqlite3.Sqlite3CRUD[Event, string]
	path string
}

// Open opens the database at path for writing: it creates the file and runs
// the migrations. With replay it also replays the spool, which a synchronous
// hook leaves to the next async writer: a backlog has no bound.
func Open(ctx context.Context, path string, busy time.Duration, replay bool) (*Ledger, error) {
	if path == "" {
		return nil, errors.New("ledger: no path")
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	l, err := open(ctx, path, busy, "")
	if err != nil {
		return nil, err
	}

	if err := l.migrate(ctx); err != nil {
		_ = l.Close()

		return nil, err
	}

	if replay {
		l.replay(ctx)
	}

	return l, nil
}

// OpenRead opens an existing database read-only: no migration, no replay, so
// reading never writes. A missing file is fs.ErrNotExist.
func OpenRead(ctx context.Context, path string) (*Ledger, error) {
	if _, err := os.Stat(path); err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	return open(ctx, path, BusyAsync, "&mode=ro")
}

func open(ctx context.Context, path string, busy time.Duration, extra string) (*Ledger, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(%d)&_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)%s",
		path, busy.Milliseconds(), extra)

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()

		return nil, fmt.Errorf("ledger: %w", err)
	}

	cfg := r3.DefaultConfig()
	cfg.Defaults.Unpaginated = true

	return &Ledger{db: db, repo: r3sqlite3.NewSqlite3CRUD[Event, string](db, r3.WithConfig(cfg)), path: path}, nil
}

// Close closes the database.
func (l *Ledger) Close() error { return l.db.Close() }

// Append writes events, ids and machine filled in where empty. An event the
// database refuses goes to the spool with the ones after it.
func (l *Ledger) Append(ctx context.Context, events ...Event) {
	fill(l.path, events)

	for i, e := range events {
		if err := l.insert(ctx, e); err != nil {
			spool(l.path, events[i:])

			return
		}
	}
}

// Filter narrows List; an empty field matches every row. Sessions is the
// exception: a non-nil empty slice, a lookup that found no session, matches
// none, so a bounded read never widens to the whole table.
type Filter struct {
	Project  string
	Task     string
	Session  string
	Kind     string
	Path     string // the payload's path: a plan, findings or verdict file
	Round    string // the payload's round: a review round
	Checkout string
	Since    time.Time
	IDs      []string
	Tasks    []string
	Sessions []string
	Kinds    []string
}

func (f Filter) filters() r3.Filters {
	var filters r3.Filters

	for column, v := range map[string]string{
		"project": f.Project, "task": f.Task, "session": f.Session, "kind": f.Kind, "p_path": f.Path, "p_round": f.Round,
		"checkout": f.Checkout,
	} {
		if v != "" {
			filters = append(filters, r3.Eq(column, v))
		}
	}

	for column, vs := range map[string][]string{"id": f.IDs, "task": f.Tasks, "session": f.Sessions, "kind": f.Kinds} {
		if len(vs) > 0 {
			filters = append(filters, r3.In(column, vs))
		}
	}

	if !f.Since.IsZero() {
		filters = append(filters, r3.Gte("at", f.Since.UTC()))
	}

	return filters
}

// none reports a filter that matches no row without asking the database.
func (f Filter) none() bool { return f.Sessions != nil && len(f.Sessions) == 0 }

// List returns the events f matches, oldest first.
func (l *Ledger) List(ctx context.Context, f Filter) ([]Event, error) {
	if f.none() {
		return nil, nil
	}

	events, _, err := l.repo.List(ctx, r3.Query{
		Filters:    f.filters(),
		Sorts:      r3.Sorts{r3.NewSortAscSpec(r3.NewFieldSpec("id"))},
		Pagination: r3.Unpaginated(),
	})
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}

	return events, nil
}

// Last returns the newest event f matches, and false when none does.
func (l *Ledger) Last(ctx context.Context, f Filter) (Event, bool, error) {
	return l.one(ctx, f, r3.NewSortDescSpec(r3.NewFieldSpec("id")))
}

// First returns the oldest event f matches, and false when none does.
func (l *Ledger) First(ctx context.Context, f Filter) (Event, bool, error) {
	return l.one(ctx, f, r3.NewSortAscSpec(r3.NewFieldSpec("id")))
}

// ReadEvents is the events f matches in the database at path, oldest first,
// what writers spooled included. A missing database has no events.
func ReadEvents(ctx context.Context, path string, f Filter) ([]Event, error) {
	_ = SyncAt(ctx, path) // a failed replay still reads what the database holds

	l, err := OpenRead(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	defer l.Close()

	return l.List(ctx, f)
}

// ReadFirst is the oldest event f matches in the database at path, what
// writers spooled included. A missing database has none.
func ReadFirst(ctx context.Context, path string, f Filter) (Event, bool, error) {
	_ = SyncAt(ctx, path) // a failed replay still reads what the database holds

	l, err := OpenRead(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return Event{}, false, nil
	}

	if err != nil {
		return Event{}, false, err
	}

	defer l.Close()

	return l.First(ctx, f)
}

// Count is how many events f matches.
func (l *Ledger) Count(ctx context.Context, f Filter) (int64, error) {
	if f.none() {
		return 0, nil
	}

	n, err := l.repo.Count(ctx, r3.Query{Filters: f.filters()})
	if err != nil {
		return 0, fmt.Errorf("ledger: %w", err)
	}

	return n, nil
}

// Record spools events for the next replay point in ctx's edition's
// ledger: a write never opens the database, so no caller waits on a
// migration or a busy lock.
func Record(ctx context.Context, events ...Event) { RecordAs(edition.From(ctx), events...) }

// RecordAs is Record into e's ledger, for the daemon acting for a batch or a
// session of an edition its context does not carry.
func RecordAs(e edition.Edition, events ...Event) {
	if len(events) == 0 {
		return
	}

	path := PathOf(e)
	if path == "" {
		return
	}

	fill(path, events)
	spool(path, events)
}

// RecordGated is Record for rows kept only inside an f10 run, as the hook's
// commits are: replay drops them for a session with no run start.
func RecordGated(ctx context.Context, events ...Event) {
	path := PathOf(edition.From(ctx))
	if len(events) == 0 || path == "" {
		return
	}

	fill(path, events)
	spoolAs(path, events, true)
}

// Sync replays the spool of ctx's edition's database into it. A reader
// calls it first, so what writers spooled is read back. With nothing
// spooled it costs a stat.
func Sync(ctx context.Context) error { return SyncAt(ctx, Path(ctx)) }

// SyncAt is Sync for the database at path.
func SyncAt(ctx context.Context, path string) error {
	if path == "" || !pending(path) {
		return nil
	}

	l, err := Open(ctx, path, BusyAsync, true)
	if err != nil {
		return err
	}

	return l.Close()
}

// migrate runs goose only when user_version lags the migrations, so an open
// of a current database costs one pragma read.
func (l *Ledger) migrate(ctx context.Context) error {
	sub, err := fs.Sub(migrations, "migrations")
	if err != nil {
		return fmt.Errorf("ledger: %w", err)
	}

	p, err := goose.NewProvider(goose.DialectSQLite3, l.db, sub, goose.WithGoMigrations(hotKeys))
	if err != nil {
		return fmt.Errorf("ledger: %w", err)
	}

	count := len(p.ListSources())

	var version int
	if err := l.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return fmt.Errorf("ledger: %w", err)
	}

	if version == count {
		return nil
	}

	if _, err := p.Up(ctx); err != nil {
		return fmt.Errorf("ledger: migrate: %w", err)
	}

	// a pragma takes no bound parameter; the count is ours, not input
	if _, err := l.db.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", count)); err != nil {
		return fmt.Errorf("ledger: %w", err)
	}

	return nil
}

// insert writes one event; a known id is left as stored.
func (l *Ledger) insert(ctx context.Context, e Event) error {
	_, err := l.repo.Upsert(ctx, e)
	if err != nil {
		return fmt.Errorf("ledger: %w", err)
	}

	return nil
}

// one is the first event f matches under sort.
func (l *Ledger) one(ctx context.Context, f Filter, sort *r3.SortSpec) (Event, bool, error) {
	if f.none() {
		return Event{}, false, nil
	}

	events, _, err := l.repo.List(ctx, r3.Query{
		Filters:    f.filters(),
		Sorts:      r3.Sorts{sort},
		Pagination: r3.NewOffsetPagination(0, 1),
	})
	if err != nil {
		return Event{}, false, fmt.Errorf("ledger: %w", err)
	}

	if len(events) == 0 {
		return Event{}, false, nil
	}

	return events[0], true, nil
}
