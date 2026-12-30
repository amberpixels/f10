package daemon

import (
	"context"

	"connectrpc.com/connect"
)

// A Caller is who makes a call on the tailnet: the device token's name, its
// scopes and the procedures they allow. A call with none in its context
// came over the unix socket, where every procedure is allowed.
type Caller struct {
	Token      string
	Scopes     []string
	Procedures []string
	// Machine is true for this machine's own user in a browser, never for a
	// device token, whatever its name or scopes.
	Machine bool
}

// OnMachine reports a call by this machine's user: over the unix socket, or
// in the browser session the local listener opened.
func OnMachine(ctx context.Context, req connect.AnyRequest) bool {
	if c, ok := CallerOf(ctx); ok {
		return c.Machine
	}

	return IsLocal(req)
}

type callerKey struct{}

type loopbackKey struct{}

// withLoopback marks ctx as a call that arrived on the loopback listener,
// the only place f10 web's code exchange answers.
func withLoopback(ctx context.Context) context.Context {
	return context.WithValue(ctx, loopbackKey{}, true)
}

func fromLoopback(ctx context.Context) bool {
	on, _ := ctx.Value(loopbackKey{}).(bool)

	return on
}

// WithCaller marks ctx as a call by c, which the tailnet's token check does
// so Hello can say what the caller may call without this package knowing
// tokens.
func WithCaller(ctx context.Context, c Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, c)
}

// CallerOf is the caller WithCaller set, and false for a local call.
func CallerOf(ctx context.Context) (Caller, bool) {
	c, ok := ctx.Value(callerKey{}).(Caller)

	return c, ok
}
