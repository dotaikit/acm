package core

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestFailuresHaveErrorShape walks the package source: every SwitchFailure is
// built by fail() (failure.go holds the one plan-fixed exception), and every
// fail() call states whether anything changed and gives a next step.
func TestFailuresHaveErrorShape(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	calls := 0
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(node ast.Node) bool {
			switch n := node.(type) {
			case *ast.CompositeLit:
				if ident, ok := n.Type.(*ast.Ident); ok && ident.Name == "SwitchFailure" && name != "failure.go" {
					t.Errorf("%s: SwitchFailure literal; build it with fail()", fset.Position(n.Pos()))
				}
			case *ast.CallExpr:
				ident, ok := n.Fun.(*ast.Ident)
				if !ok || ident.Name != "fail" {
					return true
				}
				calls++
				if len(n.Args) != 4 {
					t.Errorf("%s: fail() needs code, what, changed, next", fset.Position(n.Pos()))
					return true
				}
				changed := n.Args[2]
				if id, ok := changed.(*ast.Ident); ok {
					if id.Name != "nothingChanged" {
						t.Errorf("%s: changed sentence %s is not nothingChanged", fset.Position(n.Pos()), id.Name)
					}
				} else if lit, ok := changed.(*ast.BasicLit); !ok {
					t.Errorf("%s: changed sentence must be a literal or nothingChanged", fset.Position(n.Pos()))
				} else if text, _ := strconv.Unquote(lit.Value); !changedSentence.MatchString(text) {
					t.Errorf("%s: %q does not say whether anything changed", fset.Position(n.Pos()), text)
				}
				if lit, ok := n.Args[3].(*ast.BasicLit); ok {
					if text, _ := strconv.Unquote(lit.Value); strings.TrimSpace(text) == "" {
						t.Errorf("%s: fail() has no next step", fset.Position(n.Pos()))
					}
				}
			}
			return true
		})
	}
	if calls < 50 {
		t.Fatalf("found %d fail() calls; the walk is not seeing the package", calls)
	}
}

func TestHasErrorShape(t *testing.T) {
	for text, want := range map[string]bool{
		"acm: error: codex is busy: another acm command is using it. Nothing was changed. Retry shortly.": true,
		"the endpoint is invalid. Nothing was changed. Run again with --endpoint <url>":                   true,
		"download failed. Current version kept. Check the network connection, then retry 'acm upgrade'.":  true,
		"the generated config.toml does not parse. The config was not saved. Check the values":            true,
		"the API key is empty or invalid":                                   false,
		"config already exists: /x/.acm/configs/codex/work":                 false,
		"no record of the last applied values.":                             false,
		"something failed. Nothing was changed.":                            false,
		"something failed. Run 'acm config list'. Nothing was changed.":     false,
		"acm: blocked the Codex upgrade. Run acm client update.":            false,
		"Grok is running (auth.json.lock). Nothing was changed. Quit Grok.": true,
	} {
		if got := HasErrorShape(text); got != want {
			t.Errorf("HasErrorShape(%q) = %v, want %v", text, got, want)
		}
	}
	if !HasErrorShape(UpdateBlockedMessage("codex")) {
		t.Errorf("UpdateBlockedMessage lacks the shape: %q", UpdateBlockedMessage("codex"))
	}
	if !HasErrorShape(InvalidConfigNameText("a..b")) {
		t.Errorf("InvalidConfigNameText lacks the shape: %q", InvalidConfigNameText("a..b"))
	}
}
