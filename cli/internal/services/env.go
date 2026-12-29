package services

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// shellEnvWait bounds the shell that prints the person's environment: an
// rc file that waits on a terminal must not hold a start for ever.
var shellEnvWait = 5 * time.Second

// plainPath is the PATH of the base environment, before the shell adds the
// person's own.
const plainPath = "/usr/local/bin:/usr/bin:/bin:/usr/sbin:/sbin"

// baseKeys are the variables the base environment keeps from the process.
var baseKeys = []string{"HOME", "USER", "LOGNAME", "SHELL", "TMPDIR", "LANG"}

// shellOnly are variables the shell sets for itself, which would mislead
// the command if passed on.
var shellOnly = []string{"PWD", "OLDPWD", "SHLVL", "_"}

const envMark = "__f10_service_env__"

// BaseEnv is the fixed environment a service starts from: who the person
// is and a plain PATH, and nothing else of the process's own, since the
// daemon's environment is whatever started it.
func BaseEnv(environ []string) []string {
	out := []string{"PATH=" + plainPath}

	for _, kv := range environ {
		key, _, ok := strings.Cut(kv, "=")
		if ok && slices.Contains(baseKeys, key) {
			out = append(out, kv)
		}
	}

	return out
}

// ShellEnv is the environment the person's interactive login shell gives
// over base, so a tool an rc file puts on PATH is found. The shell prints
// its environment between two marks, since an rc file may print too.
func ShellEnv(ctx context.Context, base []string) ([]string, error) {
	shell := lookup(base, "SHELL")
	if shell == "" {
		return base, errors.New("no SHELL to read the environment from")
	}

	ctx, cancel := context.WithTimeout(ctx, shellEnvWait)
	defer cancel()

	// the shell is the person's own, named by their environment
	cmd := exec.CommandContext(ctx, shell, "-ilc",
		"printf '%s' "+envMark+"; env -0; printf '%s' "+envMark)
	cmd.Env = base
	// a shell that outlives the deadline holding the pipe must not hold Output
	cmd.WaitDelay = time.Second

	out, err := cmd.Output()
	if ctx.Err() != nil {
		return base, fmt.Errorf("%s did not answer in %s", shell, shellEnvWait)
	}

	_, rest, found := bytes.Cut(out, []byte(envMark))
	body, _, closed := bytes.Cut(rest, []byte(envMark))

	if !found || !closed {
		if err == nil {
			err = errors.New("it printed no environment")
		}

		return base, fmt.Errorf("%s: %w", shell, err)
	}

	var env []string

	for kv := range bytes.SplitSeq(body, []byte{0}) {
		key, _, ok := strings.Cut(string(kv), "=")
		if ok && key != "" && !slices.Contains(shellOnly, key) {
			env = append(env, string(kv))
		}
	}

	if len(env) == 0 {
		return base, fmt.Errorf("%s printed an empty environment", shell)
	}

	return env, nil
}

func lookup(env []string, key string) string {
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && k == key {
			return v
		}
	}

	return ""
}

// withVars lays vars over env, a later value replacing an earlier one.
func withVars(env []string, vars map[string]string) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		key, _, _ := strings.Cut(kv, "=")
		_, replaced := vars[key]

		return replaced
	})

	for _, key := range sortedKeys(vars) {
		out = append(out, key+"="+vars[key])
	}

	return out
}

func sortedKeys(m map[string]string) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	slices.Sort(keys)

	return keys
}

// processEnv is the wrapper's own environment, a var so a test sets it.
var processEnv = os.Environ
