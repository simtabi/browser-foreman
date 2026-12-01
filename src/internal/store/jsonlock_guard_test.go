package store

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every JSON store method takes s.lock(), which holds the folder across processes; none takes s.mu alone, which a
// second process does not see. Measured 2026-11-30: 34 methods in 6 files.
func TestEveryJSONMethodTakesTheFolderLock(t *testing.T) {
	files, _ := filepath.Glob("*.go")
	method := regexp.MustCompile(`(?m)^func \(s \*JSONStore\) `)
	read, locked, direct := 0, 0, 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if !method.MatchString(src) {
			continue
		}
		read++
		locked += strings.Count(src, "defer s.lock()()")
		for _, body := range method.Split(src, -1)[1:] {
			if strings.Contains(body, "s.mu.Lock()") && !strings.HasPrefix(body, "lock() func()") {
				direct++
				t.Errorf("%s: a JSON store method takes s.mu itself: %.60s", f, body)
			}
		}
	}
	if read < 6 || locked < 34 {
		t.Fatalf("read %d files with JSON store methods and found %d locked methods; want at least 6 and 34", read, locked)
	}
}
