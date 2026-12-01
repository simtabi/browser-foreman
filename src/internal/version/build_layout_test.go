package version

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"
)

// build/ holds the build's inputs, one folder per system with self-describing binaries, and on macOS the app
// (`make app`): nothing else, no build/dist/ and no per-target folders (owner, 2026-11-04; the app, 2026-12-01).
var (
	buildTop  = map[string]bool{"targets.txt": true, "nfpm.yaml": true, "checksums.txt": true, "archives": true}
	buildOSes = map[string]bool{"macos": true, "linux": true, "windows": true, "freebsd": true}
	binName   = regexp.MustCompile(`^browser-foreman(\.exe|_(macos|linux|windows|freebsd)_(amd64|arm64|universal)(\.exe)?)?$`)
	appName   = "Browser Foreman.app"
	// finder is the folder metadata macOS's Finder writes into any folder it shows, which opening the app from
	// build/macos/ does.
	finder = ".DS_Store"
)

// buildProblems lists what in root breaks the layout, and how many entries it read.
func buildProblems(root string) (problems []string, read int) {
	top, err := os.ReadDir(root)
	if err != nil {
		return []string{err.Error()}, 0
	}
	for _, e := range top {
		read++
		name := e.Name()
		switch {
		case buildTop[name], name == finder:
		case buildOSes[name] && e.IsDir():
			inner, err := os.ReadDir(filepath.Join(root, name))
			if err != nil {
				problems = append(problems, err.Error())
				continue
			}
			for _, f := range inner {
				read++
				switch {
				case name == "macos" && f.Name() == appName && f.IsDir(), f.Name() == finder:
				case f.Type().IsRegular() && binName.MatchString(f.Name()):
				default:
					problems = append(problems, filepath.Join(name, f.Name()))
				}
			}
		default:
			problems = append(problems, name)
		}
	}
	return problems, read
}

func TestTheBuildFolderHoldsOnlyItsLayout(t *testing.T) {
	problems, read := buildProblems(filepath.Join("..", "..", "..", "build"))
	if read < 1 { // build/targets.txt is tracked, so even a fresh checkout has it
		t.Fatalf("read %d entries in build/; the guard is not looking at the build folder", read)
	}
	if len(problems) > 0 {
		t.Fatalf("build/ holds what its layout does not allow: %v", problems)
	}
}

// The guard fails on a stray file, a per-target folder and an app anywhere but macos/.
func TestTheBuildGuardCanFail(t *testing.T) {
	root := t.TempDir()
	for _, d := range []string{"macos/" + appName, "linux/browser-foreman_linux_amd64", "dist", "windows/" + appName} {
		if err := os.MkdirAll(filepath.Join(root, filepath.FromSlash(d)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"targets.txt", "macos/browser-foreman_macos_universal", "linux/notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(f)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	problems, _ := buildProblems(root)
	want := map[string]bool{"dist": true, filepath.Join("linux", "browser-foreman_linux_amd64"): true, filepath.Join("linux", "notes.txt"): true, filepath.Join("windows", appName): true}
	if len(problems) != len(want) {
		t.Fatalf("problems %v; want exactly %v", problems, want)
	}
	for _, p := range problems {
		if !want[p] {
			t.Fatalf("unexpected problem %q (all: %v)", p, problems)
		}
	}
}

// A local build is named by the release tags only: the Go module's src/vX.Y.Z tag sits on the same commit, and
// `git describe --tags` alone named builds "src/v0.3.0-1-g…".
func TestLocalBuildsAreNamedByReleaseTags(t *testing.T) {
	mk, err := os.ReadFile(filepath.Join("..", "..", "..", "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^VERSION \?= \$\(shell git describe (.*)\)$`).FindSubmatch(mk)
	if m == nil {
		t.Fatal("no VERSION ?= $(shell git describe …) line in the Makefile")
	}
	if !regexp.MustCompile(`--match 'v\[0-9\]\*'`).Match(m[1]) {
		t.Fatalf("VERSION's git describe does not keep to v* tags: %s", m[1])
	}
}
