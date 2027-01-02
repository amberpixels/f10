package daemon

import (
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/amberpixels/f10/cli/internal/edition"
	"github.com/amberpixels/f10/cli/internal/flock"
	"github.com/amberpixels/f10/cli/internal/ownbinary"
	"github.com/amberpixels/f10/cli/internal/storage"
	"github.com/amberpixels/f10/cli/internal/textx"
)

// RunDir holds the socket, the locks, the logs and the drained runs:
// F10_RUN_DIR, else $XDG_RUNTIME_DIR/f10, else ~/.f10/run.
func RunDir() string {
	if d := os.Getenv("F10_RUN_DIR"); d != "" {
		return d
	}

	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, "f10")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}

	return filepath.Join(storage.UserDir(home), "run")
}

// SocketPath is where the daemon listens.
func SocketPath(dir string) string { return filepath.Join(dir, "daemon.sock") }

// LogPath is the daemon's own log.
func LogPath(dir string) string { return filepath.Join(dir, "daemon.log") }

// ExitPath is the file holding a drive log's exit, once its process ended.
func ExitPath(log string) string { return log + ".exit" }

// ReportPath is the file holding a drive log's last report, which a
// follower of several batches prints whole instead of streaming it.
func ReportPath(log string) string { return log + ".report" }

// ReportFileEnv names the file a batch the daemon runs writes each report
// to, ReportPath of its log.
const ReportFileEnv = "F10_BATCH_REPORT"

// A Report is a drive log's last report as its sidecar holds it: the log
// offset where the report starts, -1 when unknown, and its text.
type Report struct {
	Offset int64
	Text   string
}

// reportOffset heads a report file, so a follower knows where in the log
// the report begins.
const reportOffset = "offset "

// WriteReport writes r to path. The drive writes it before the log copy,
// so a follower that reads the offset never streams the report too.
func WriteReport(path string, r Report) error {
	body := r.Text
	if r.Offset >= 0 {
		body = reportOffset + strconv.FormatInt(r.Offset, 10) + "\n" + body
	}

	return os.WriteFile(path, []byte(body), 0o600)
}

// ReadReport is log's last report, false when the drive wrote none.
func ReadReport(log string) (Report, bool) {
	raw, err := os.ReadFile(ReportPath(log))
	if err != nil {
		return Report{}, false
	}

	r := Report{Offset: -1, Text: string(raw)}

	if head, rest, ok := strings.Cut(r.Text, "\n"); ok && strings.HasPrefix(head, reportOffset) {
		if n, err := strconv.ParseInt(strings.TrimPrefix(head, reportOffset), 10, 64); err == nil {
			r.Offset, r.Text = n, rest
		}
	}

	return r, true
}

// followSuffix names a follower's lock beside the log it tails.
const followSuffix = ".follow-"

// FollowLease marks log as followed by this process until release, which
// also removes the lock file: nothing else locks a per-pid name.
func FollowLease(log string) (func(), error) {
	path := log + followSuffix + strconv.Itoa(os.Getpid())

	l, err := flock.Acquire(path, "pid="+strconv.Itoa(os.Getpid()))
	if err != nil {
		return func() {}, err
	}

	return func() {
		l.Release()
		_ = os.Remove(path)
	}, nil
}

// Followed reports whether any live process follows log. A lock a killed
// follower left behind reads unfollowed, because flock decides, not the file.
func Followed(log string) bool {
	locks, _ := filepath.Glob(log + followSuffix + "*")
	for _, path := range locks {
		if _, held := flock.Probe(path); held {
			return true
		}
	}

	return false
}

// removeLogFiles removes a pruned log's sidecars and stray follow locks.
func removeLogFiles(log string) {
	_ = os.Remove(ExitPath(log))
	_ = os.Remove(ReportPath(log))

	locks, _ := filepath.Glob(log + followSuffix + "*")
	for _, path := range locks {
		_ = os.Remove(path)
	}
}

// ExitResume is a drive's exit when an answer came as it stopped: the
// daemon that runs it starts it again with --resume.
const ExitResume = 8

// Why a drive exited ExitDrained or ExitResume.
const (
	ReasonUpgrade = "upgrade" // the next daemon resumes it
	ReasonStopped = "stopped" // f10 daemon stop: it waits for its next run
	ReasonResumed = "resumed" // this daemon started it again
)

// An Exit is how a drive's process ended: its code, why it drained, and
// its record number, 0 when it never opened one.
type Exit struct {
	Code   int
	Reason string
	Drive  int
}

// writeExit records exit beside the log, as `<code> <drive> [<reason>]`.
func writeExit(log string, exit Exit) error {
	body := strconv.Itoa(exit.Code) + " " + strconv.Itoa(exit.Drive)
	if exit.Reason != "" {
		body += " " + exit.Reason
	}

	return os.WriteFile(ExitPath(log), []byte(body+"\n"), 0o600)
}

// ReadExit is how a drive's log ended, false while it runs.
func ReadExit(log string) (Exit, bool) {
	raw, err := os.ReadFile(ExitPath(log))
	if err != nil {
		return Exit{}, false
	}

	f := strings.Fields(string(raw))
	if len(f) < 2 {
		return Exit{}, false
	}

	var exit Exit

	exit.Code, err = strconv.Atoi(f[0])
	if err != nil {
		return Exit{}, false
	}

	exit.Drive, _ = strconv.Atoi(f[1])
	if len(f) > 2 {
		exit.Reason = f[2]
	}

	return exit, true
}

// APIVersion is the control-plane API version this binary serves and
// calls; it rises only when a v2 package lands.
const APIVersion = 1

// Info is what Hello answers: which daemon runs, and whether it is stopping.
// Refreshes marks a daemon a newer release refreshes instead of draining.
// HandsOver marks one that hands its batches over at once and queues starts
// meanwhile. Without it, the daemon waits for its batches to end. Refresh
// names the newer release.
type Info struct {
	Version   string
	API       int
	PID       int
	Started   time.Time
	Stopping  bool
	Refreshes bool
	HandsOver bool
	Refresh   *Refresh
}

// Waits reports a daemon of an older release that waits for its batches to
// end before version refreshes it, and refuses a new batch meanwhile.
func (i Info) Waits(version string) bool {
	return i.Refreshes && !i.HandsOver && Newer(version, i.Version)
}

// handingOver is a daemon moving its batches to a newer release, which a
// client keeps meanwhile. One with no batch is gone in a moment, so a client
// waits for it and starts the newer daemon itself.
func (i Info) handingOver() bool {
	return i.Stopping && i.HandsOver && i.Refresh != nil && i.Refresh.Batches > 0
}

// waitingLine tells a client why it waits for a stopping daemon. to is the
// release that replaces it, "" when none does.
func (i Info) waitingLine(to string) string {
	does := "is stopping"

	switch {
	case i.Refresh != nil && i.Refresh.Rebuilt:
		does = "is restarting on its rebuilt binary"
	case i.Refresh != nil:
		does = "is upgrading to " + i.Refresh.Version
	case to != "":
		does = "is upgrading to " + to
	}

	return "the " + edition.CLI() + " daemon " + does + " once the work in flight ends: " +
		edition.CLI() + " daemon status shows it"
}

// A Refresh is a newer release a daemon waits to hand over to, or its own
// binary rebuilt in place, and the batches it waits for.
type Refresh struct {
	Version string
	Batches int
	Rebuilt bool // the daemon's own binary was rebuilt at the same version
}

// String is how every surface shows a pending refresh.
func (r Refresh) String() string {
	version := r.Version
	if r.Rebuilt {
		version += " (rebuilt)"
	}

	return fmt.Sprintf(
		"refresh pending: %s, after %d %s",
		version,
		r.Batches,
		textx.Plural(r.Batches, "batch", "batches"),
	)
}

// ExitRefreshPending was f10 start's exit while a daemon waited to refresh.
// Nothing returns it, because daemons hand over at once. It stays reserved
// so a script that reads 9 never meets another meaning for it.
const ExitRefreshPending = 9

// A VersionLockedError is a client older than the daemon, outside any batch:
// it would run the work on a release it was not built for. Own is the client's
// copy, which decides how to update it.
type VersionLockedError struct {
	Client, Daemon string
	Own            ownbinary.Own
}

func (e *VersionLockedError) Error() string { return lockMessage(e.Client, e.Daemon, e.Own) }

// lockMessage names what to move when a client is older than its daemon. A
// custom edition runs the release its manifest pins, so a session restart
// would load the same one: the pin has to move.
func lockMessage(client, daemon string, own ownbinary.Own) string {
	if e := edition.Process(); !e.IsDefault() {
		return fmt.Sprintf("the %s edition runs f10 %s and the daemon runs %s: update the %s edition; "+
			"its maintainer moves the manifest's `f10:` pin to %s and rebuilds it with `%s edition build --manifest`",
			e.Name(), client, daemon, e.Name(), daemon, edition.DefaultName)
	}

	msg := fmt.Sprintf("this "+edition.CLI()+" is %s and the "+edition.CLI()+" daemon runs %s", client, daemon)
	if fix := updateOwn(own, daemon); fix != "" {
		msg += ": " + fix
	}

	return msg
}

// updateOwn is how the person at the client brings its copy to version, "" when
// nobody is there to type. A restart loads the plugin's own copy alone.
func updateOwn(own ownbinary.Own, version string) string {
	switch {
	case own.Place == ownbinary.Elsewhere:
		return ""
	case own.Place == ownbinary.Session && own.Kind == ownbinary.Plugin:
		return "restart this Claude Code session to load " + version + " (/exit, then claude --continue)"
	}

	if fix := own.Update(version); fix != "" {
		return "it ran from " + own.Path + "; " + fix
	}

	return "it ran from " + own.Path + ", and this copy has to be " + version + " too"
}

// Status is what the daemon runs and watches, with who it is.
type Status struct {
	Info

	Runs    []Run
	Watches []Watch
	Remote  RemoteState
	// Drain is set while the daemon stops, nil from one that runs on
	Drain *Drain
}

// A Drain is a stopping daemon's wait: when it began, when it ends at the
// latest, and the calls it waits for. The batches and the watch passes it
// waits for too are in the Status.
type Drain struct {
	Since, Until time.Time
	Calls        []PendingCall
}

// A PendingCall is a call in flight that ends by itself, such as
// RunService/Finish, or work done for no call, by a name of its own.
type PendingCall struct {
	Name  string
	Since time.Time
}

// A RemoteListener is the daemon's listener on the tailnet: the address to
// bind, the peers it accepts and the check in front of the API. The daemon
// command builds it, so this package knows nothing of tokens.
type RemoteListener interface {
	// Addr is the address to bind and whether the user's setting is on;
	// with no address, the third value says why none is wanted or possible.
	Addr() (addr string, on bool, why string)
	Listen(ln net.Listener) net.Listener
	Handler(h http.Handler) http.Handler
}

// A LocalListener is the daemon's listener on 127.0.0.1, where
// f10 web is served. It gives the port to try, the check in front of
// the API and the one-time codes a browser signs in with. The daemon command
// builds it, so this package knows nothing of tokens.
type LocalListener interface {
	Port() int
	Handler(api http.Handler, port int) http.Handler
	Code() (string, error)
	Exchange(code string) (token string, ok bool)
}

// A RemoteTLS listener serves HTTPS once it holds a certificate, because a
// browser installs a web app and shows notifications only over HTTPS.
type RemoteTLS interface {
	// TLS is the config to serve with and the host name its certificate
	// names; a nil config comes with why there is none, and the listener
	// serves plain HTTP meanwhile.
	TLS() (cfg *tls.Config, host string, why string)
}

// A RemoteRetry listener fetches its certificate now when asked, past the
// background retry's hourly spacing.
type RemoteRetry interface {
	RetryTLS() (cfg *tls.Config, host string, why string)
}

// RemoteState is the tailnet listener as the daemon last reconciled it.
type RemoteState struct {
	Enabled     bool
	Addr        string // bound; "" when none is
	Reason      string // why none is bound
	URL         string // f10 web's address while bound
	HTTPS       bool
	HTTPSReason string // why the listener serves plain HTTP
}

// A Run is one drive process the daemon supervises.
type Run struct {
	Root  string    `json:"root"`
	Dir   string    `json:"dir"`
	Drive int       `json:"drive,omitempty"` // 0 until the drive printed its number
	PID   int       `json:"pid"`
	Since time.Time `json:"since"`
	Log   string    `json:"log"`
}

// A Watch is one project the daemon watches for tasks no drive owns: a
// `watch --pass` in its main checkout every few minutes.
type Watch struct {
	Root string    `json:"root"`
	Dir  string    `json:"dir"`           // the main checkout
	Last time.Time `json:"last,omitzero"` // when the last pass ended
	Exit int       `json:"exit"`          // its exit code
	Log  string    `json:"log"`           // the project's pass log
	// Since is when the running pass began, zero between passes, so a pass
	// that hangs shows instead of the last one's exit
	Since time.Time `json:"since,omitzero"`
}

// ExitNothingWatched is a pass's exit when the project has no task left
// to watch: the daemon stops watching it.
const ExitNothingWatched = 7

// NumberFileEnv names the file a batch the daemon runs writes its record
// number to, once the record is open.
const NumberFileEnv = "F10_BATCH_FILE"

// ReportPaneEnv names the agent host pane a start came from. Only a client
// that does not follow its batch sets it, and the batch records it for the
// daemon's delivery, which prompts it under reports: pane alone.
const ReportPaneEnv = "F10_REPORT_PANE"

// ResumeEnv is set on every batch a daemon runs that starts an ExitResume
// again. A batch under an older daemon, which lacks it, names the resume
// command instead of exiting for a restart that never comes.
const ResumeEnv = "F10_BATCH_RESUMES"

// A DriveSpec is one drive to run: its arguments, where it was typed, its
// project's storage root, its environment, and the record a resume names.
type DriveSpec struct {
	Argv   []string
	Dir    string
	Root   string
	Env    []string
	Resume int
	// Edition is the caller's, which a new batch records. A resumed batch
	// keeps the one its record holds
	Edition string
	// CutSkills are the skills the caller's edition cut, which a new batch
	// records beside Edition
	CutSkills []string
}

// ErrStopping is a drive refused because a stop drains the daemon.
var ErrStopping = errors.New("the daemon is stopping: run the command again")

// ErrNotRunning is a socket nobody listens on.
var ErrNotRunning = errors.New("no f10 daemon is running")

// callTimeout bounds one call.
const callTimeout = 10 * time.Second

// Newer reports a strictly newer than b, both release versions
// (`0.46.0`, `v0.46.0`); a development build is newer than nothing, and
// nothing is newer than it, so it is replaced only by `f10 daemon stop`.
func Newer(a, b string) bool {
	x, okA := release(a)
	y, okB := release(b)

	if !okA || !okB {
		return false
	}

	for i := range x {
		if x[i] != y[i] {
			return x[i] > y[i]
		}
	}

	return false
}

func release(v string) ([3]int, bool) {
	var out [3]int

	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 3 {
		return out, false
	}

	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}

		out[i] = n
	}

	return out, true
}
