package doctor

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/amberpixels/f10/cli/internal/edition"
)

// RemoteState is what the remote check reads: the listener's setting, the
// Tailscale address, what the running daemon bound, and the service.
type RemoteState struct {
	Enabled   bool
	Port      int
	MCP       bool   // MCP tools served on the listener at /mcp
	ConfigErr string // the setting does not read

	Tailnet string // this machine's Tailscale address; "" when Tailscale is down

	DaemonRunning bool
	Bound         string // the address the daemon listens on
	Reason        string // why it does not
	URL           string // the web client's address while bound
	HTTPSReason   string // why the listener serves plain HTTP

	ServiceFile      string // "" on a platform with no service
	ServiceInstalled bool
	ServiceProgram   string
	ProgramMissing   bool // the program the service runs is gone
}

// releaseDir is a path segment naming a release, as a marketplace plugin's
// versioned install directory does.
var releaseDir = regexp.MustCompile(`/v?(\d+\.\d+\.\d+)/`)

// pinnedRelease is the release a program's path pins, "" for a path that
// names none and so follows upgrades.
func pinnedRelease(program string) string {
	m := releaseDir.FindAllStringSubmatch(program, -1)
	if m == nil {
		return ""
	}

	return m[len(m)-1][1]
}

// remoteScope is what a remote problem affects: only remote calls.
var remoteScope = []string{"remote"}

func checkRemote(env *Env) Result {
	r := Result{Name: CheckRemote}

	st := env.Remote
	if st == nil || (!st.Enabled && !st.ServiceInstalled && st.ConfigErr == "") {
		r.Status = StatusNotNeeded
		r.Detail = "the tailnet listener is off and no service is installed (" + edition.CLI() + " remote on)"

		return r
	}

	problem := func(detail, remedy string) Result {
		r.Status, r.Scope, r.Detail, r.Remedy = StatusProblem, remoteScope, detail, remedy

		return r
	}

	switch {
	case st.ConfigErr != "":
		return problem(st.ConfigErr, "fix the file, or delete it and run "+edition.CLI()+" remote on")
	case st.ServiceInstalled && st.ProgramMissing:
		return problem("the service runs "+st.ServiceProgram+", which is gone", edition.CLI()+" remote install")
	case st.ServiceInstalled && older(pinnedRelease(st.ServiceProgram), env.Version):
		return problem(fmt.Sprintf("the service runs %s, the %s release, and this "+edition.CLI()+" is %s",
			st.ServiceProgram, pinnedRelease(st.ServiceProgram), env.Version), edition.CLI()+" remote install")
	case st.Enabled && st.Tailnet == "":
		return problem("the listener is on, but this machine has no Tailscale address", "start Tailscale: tailscale up")
	case st.Enabled && st.DaemonRunning && st.Bound == "":
		return problem("the daemon is not listening on the tailnet: "+st.Reason, edition.CLI()+" daemon logs")
	case st.Bound != "" && st.HTTPSReason != "":
		return problem(
			"the web client serves plain HTTP, so it does not install or notify: "+st.HTTPSReason,
			"enable HTTPS certificates on the DNS page of the tailnet's admin console, then "+edition.CLI()+" remote on",
		)
	}

	var parts []string

	if st.Enabled {
		parts = append(parts, fmt.Sprintf("listener on, port %d", st.Port))
	} else {
		parts = append(parts, "listener off")
	}

	if st.Tailnet != "" {
		parts = append(parts, "Tailscale "+st.Tailnet)
	}

	switch {
	case st.URL != "":
		parts = append(parts, "web client at "+st.URL)
	case st.Bound != "":
		parts = append(parts, "daemon listening on "+st.Bound)
	case !st.DaemonRunning:
		parts = append(parts, "no daemon running")
	}

	switch {
	case st.Enabled && st.MCP && st.Bound != "":
		// the web client's URL is the HTTPS one once a certificate is in
		// place, and the plain address then only redirects to it
		base := st.URL
		if base == "" {
			base = "http://" + st.Bound + "/"
		}

		parts = append(parts, "MCP tools at "+strings.TrimSuffix(base, "/")+"/mcp")
	case st.Enabled && st.MCP:
		parts = append(parts, "MCP on")
	}

	switch {
	case st.ServiceInstalled:
		parts = append(parts, "service "+st.ServiceFile)
	case st.ServiceFile != "":
		parts = append(parts, "no service: "+edition.CLI()+" remote install starts the daemon after a reboot")
	}

	r.Status, r.Detail = StatusOK, strings.Join(parts, "; ")

	return r
}
