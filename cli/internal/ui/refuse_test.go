package ui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// declineExempt are the refusals that carry no message, by file: the caller
// reads the exit code as an answer, never as text, so a fix line has no reader.
var declineExempt = []string{
	"internal/command/review/reviewround.go", // review round with no next round: the skills act on exit 3
}

// TestEveryRefusalNamesItsFix fails on an ExitUsage or ExitDeclined exit
// made without Refuse, so a new refusal cannot land without its fix line.
func TestEveryRefusalNamesItsFix(t *testing.T) {
	t.Parallel()

	cli := filepath.Join("..", "..")

	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(cli, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}

			rel, _ := filepath.Rel(cli, path)
			rel = filepath.ToSlash(rel)

			if d.IsDir() {
				if rel == "internal/ui" || d.Name() == "testdata" {
					return filepath.SkipDir
				}

				return nil
			}

			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") ||
				slices.Contains(declineExempt, rel) {
				return nil
			}

			fset := token.NewFileSet()

			f, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}

			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}

				if code, ok := refusalExit(call); ok {
					t.Errorf("%s: an exit with %s and no fix line; use ui.Refuse", fset.Position(call.Pos()), code)
				}

				return true
			})

			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// refusalExit reports ui.Exit(code, ...) or cli.Exit(msg, code) whose code
// is ExitUsage or ExitDeclined.
func refusalExit(call *ast.CallExpr) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Exit" {
		return "", false
	}

	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return "", false
	}

	at := -1

	switch pkg.Name {
	case "ui":
		at = 0
	case "cli":
		at = 1
	}

	if at < 0 || len(call.Args) <= at {
		return "", false
	}

	code, ok := call.Args[at].(*ast.SelectorExpr)
	if !ok || (code.Sel.Name != "ExitUsage" && code.Sel.Name != "ExitDeclined") {
		return "", false
	}

	return code.Sel.Name, true
}
