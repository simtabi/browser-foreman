package version

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strings"
	"testing"
)

// Tests never see the real home folder: `make test` (and CI, which runs it) points HOME and the XDG folders at a new
// temporary folder, so code that finds the user's configuration, state, browser profiles or Claude's settings finds
// empty ones there. This fails when the tests run with the real home, which is where a test would touch it.
func TestTestsRunWithAThrowawayHome(t *testing.T) {
	real := os.Getenv("BROFO_REAL_HOME")
	if real == "" {
		u, err := user.Current()
		if err != nil {
			t.Fatalf("cannot tell the real home folder: %v", err)
		}
		real = u.HomeDir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if samePath(home, real) {
		t.Fatalf("the tests run with the real home folder (%s): run them with `make test`, which gives them a throwaway one", home)
	}
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"} {
		if v := os.Getenv(k); v == "" || strings.HasPrefix(filepath.Clean(v)+"/", filepath.Clean(real)+"/") {
			t.Errorf("%s is %q: it must be set, and outside the real home folder", k, v)
		}
	}
}

// The throwaway HOME is a guard only while no test goes around it: os/user reads the account's real home from the
// system, whatever HOME says. This fails on a test that calls user.Current, user.Lookup or user.LookupId (this file
// excepted).
func TestTestsDoNotLookUpTheAccountsHome(t *testing.T) {
	n, found := 0, []string{}
	err := filepath.WalkDir(filepath.Join("..", ".."), func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, "_test.go") || filepath.Base(path) == "home_test.go" {
			return err
		}
		n++
		got, err := accountLookups(path, nil)
		found = append(found, got...)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if n < 100 {
		t.Fatalf("read only %d test files; the walk has lost its way", n)
	}
	for _, f := range found {
		t.Errorf("a test looks up the account's real home folder (use t.TempDir and the HOME make test gives): %s", f)
	}
	planted := "package p\nimport \"os/user\"\nfunc f() { u, _ := user.Current(); _ = u }\n"
	if got, _ := accountLookups("planted_test.go", []byte(planted)); len(got) != 1 {
		t.Fatalf("the check cannot find a planted user.Current: %v", got)
	}
}

func accountLookups(path string, src any) ([]string, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return nil, err
	}
	var out []string
	ast.Inspect(f, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if ok && id.Name == "user" && (sel.Sel.Name == "Current" || sel.Sel.Name == "Lookup" || sel.Sel.Name == "LookupId") {
			out = append(out, fset.Position(sel.Pos()).String())
		}
		return true
	})
	return out, nil
}

func samePath(a, b string) bool {
	ra, err1 := filepath.EvalSymlinks(a)
	rb, err2 := filepath.EvalSymlinks(b)
	if err1 != nil || err2 != nil {
		return filepath.Clean(a) == filepath.Clean(b)
	}
	return ra == rb
}
