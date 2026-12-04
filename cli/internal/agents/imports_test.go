package agents_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestOnlyAgentHostReachesHerdr keeps Herdr behind agentctl: only the
// package that chooses the host imports it, and only herdr reads its
// variables, so a second host is one new package. It parses the files
// rather than running go list, so it needs no toolchain subprocess.
func TestOnlyAgentHostReachesHerdr(t *testing.T) {
	const herdr = "github.com/amberpixels/f10/cli/internal/herdr"

	root := filepath.Join("..", "..")
	importers := []string{filepath.Join("internal", "agenthost"), filepath.Join("internal", "herdr")}
	// test support simulates or clears a Herdr environment on purpose
	readers := []string{
		filepath.Join("internal", "herdr"), filepath.Join("internal", "testenv"), filepath.Join("internal", "testkit"),
	}

	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}

		rel, _ := filepath.Rel(root, filepath.Dir(path))

		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}

		for _, imp := range f.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == herdr && !slices.Contains(importers, rel) {
				t.Errorf("%s imports %s: reach the host through agentctl and agenthost", path, herdr)
			}
		}

		if slices.Contains(readers, rel) {
			return nil
		}

		ast.Inspect(f, func(n ast.Node) bool {
			if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if s, _ := strconv.Unquote(lit.Value); strings.HasPrefix(s, "HERDR_") {
					t.Errorf("%s names %s: ask the backend (Here, EnvPrefixes) instead", path, s)
				}
			}

			return true
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
