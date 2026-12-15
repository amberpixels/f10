package main

import (
	"context"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// distDir is the built default edition a run loads, relative to the
// checkout: the plugin the marketplace installs, not the source, whose skills
// carry include fences instead of their steps.
const distDir = "dist/f10"

// buildEdition renders the plugin source at src into out with bin, the
// stamped f10 the shim built, so the command reference matches the release.
func buildEdition(ctx context.Context, bin, src, out string) error {
	cmd := exec.CommandContext(ctx, bin, "edition", "build", "--source", src, "--out", out)
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("building the plugin from %s: %w: %s", src, err, lastLine(string(b)))
	}

	return nil
}

// checkDist refuses a dist/f10 that differs from a fresh build of the
// source, before any spend, because a run on it would measure stale prose.
// f10 edition build --check owns the comparison, as just lint's does.
func checkDist(ctx context.Context, root, bin string) error {
	cmd := exec.CommandContext(ctx, bin, "edition", "build", "--check",
		"--source", root, "--out", filepath.Join(root, filepath.FromSlash(distDir)))
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s; run `just build`", strings.TrimPrefix(lastLine(string(b)), "f10: "))
	}

	return nil
}
