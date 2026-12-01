package macapp

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/simtabi/browser-foreman/src/internal/notify"
)

// The app holds its launcher and the binary, both executable, an Info.plist that names the launcher, and an icon with
// every size macOS asks for.
func TestTheAppHoldsItsLauncherBinaryPlistAndIcon(t *testing.T) {
	dir := filepath.Join(t.TempDir(), Name+".app")
	bin := []byte("\xcf\xfa\xed\xfe a binary")
	if err := (Bundle{Binary: bin, Version: "0.3.0-rc.1", Icon: notify.IconPNG}).Write(dir); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"Contents/MacOS/" + Name, "Contents/MacOS/browser-foreman"} {
		st, err := os.Stat(filepath.Join(dir, f))
		if err != nil || st.Mode().Perm()&0o111 == 0 {
			t.Fatalf("%s: %v, mode %v; want an executable", f, err, st)
		}
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "Contents/MacOS/browser-foreman")); !bytes.Equal(got, bin) {
		t.Fatal("the binary in the app is not the one given")
	}
	if l, _ := os.ReadFile(filepath.Join(dir, "Contents/MacOS/"+Name)); !strings.Contains(string(l), `/browser-foreman" launch`) {
		t.Fatalf("launcher: %s", l)
	}
	plist, _ := os.ReadFile(filepath.Join(dir, "Contents/Info.plist"))
	for _, want := range []string{
		"<key>CFBundleExecutable</key><string>" + Name + "</string>",
		"<key>CFBundleIdentifier</key><string>" + BundleID + "</string>",
		"<key>CFBundleShortVersionString</key><string>0.3.0</string>",
		"<key>CFBundleVersion</key><string>0.3.0-rc.1</string>",
		"<key>LSUIElement</key><true/>",
	} {
		if !strings.Contains(string(plist), want) {
			t.Errorf("Info.plist lacks %s", want)
		}
	}
	icns, _ := os.ReadFile(filepath.Join(dir, "Contents/Resources/AppIcon.icns"))
	if string(icns[:4]) != "icns" || int(binary.BigEndian.Uint32(icns[4:8])) != len(icns) {
		t.Fatalf("not an icns file of its stated length: %q %d", icns[:4], len(icns))
	}
	var tags []string
	for i := 8; i < len(icns); {
		n := int(binary.BigEndian.Uint32(icns[i+4 : i+8]))
		tags = append(tags, string(icns[i:i+4]))
		if !bytes.HasPrefix(icns[i+8:], []byte("\x89PNG")) {
			t.Fatalf("element %s is not a PNG", icns[i:i+4])
		}
		i += n
	}
	if len(tags) != len(icnsTypes) {
		t.Fatalf("icon elements %v; want %d", tags, len(icnsTypes))
	}
}

func TestAnAppFolderEndsInDotApp(t *testing.T) {
	if err := (Bundle{Binary: []byte("x"), Icon: notify.IconPNG}).Write(t.TempDir()); err == nil {
		t.Fatal("wrote an app to a folder not ending in .app")
	}
}

func TestShortVersionIsNumeric(t *testing.T) {
	for in, want := range map[string]string{"0.3.0": "0.3.0", "v0.3.0-rc.1": "0.3.0", "v0.3.0-12-gabc1234-dirty": "0.3.0", "cb2dee4": "0.0.0", "1.2": "0.0.0"} {
		if got := shortVersion(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
