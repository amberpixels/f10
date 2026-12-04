package gitx

import "context"

// What says a branch with no request was pushed once.
const (
	SignOrigin   = "origin has a copy"
	SignUpstream = "an upstream origin lacks" // a request merged there the host no longer lists
)

// PushedSign is the one proof that a branch was pushed: "" when origin has
// no copy and it tracks no upstream of its own, else the sign that it was.
// An upstream counts only when it names the branch itself, because a branch
// created from origin/<base> tracks the base and was never pushed.
func PushedSign(ctx context.Context, dir, branch string, onOrigin bool) (string, error) {
	if onOrigin {
		return SignOrigin, nil
	}

	upstream, err := Config(ctx, dir, "branch."+branch+".merge")

	switch {
	case err != nil:
		return "", err
	case upstream == "refs/heads/"+branch:
		return SignUpstream, nil
	}

	return "", nil
}
