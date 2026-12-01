// Package macapp writes Browser Foreman.app: a macOS app bundle around the browser-foreman binary, so the program can
// be opened from Finder, Launchpad or the Dock. The app has no window: opening it runs `browser-foreman launch`, which
// starts the server in the background when it is not running and opens the page in the default browser.
package macapp

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"strings"
)

// Name is the app's name, in Finder and as its folder (Name + ".app").
const Name = "Browser Foreman"

// BundleID identifies the app to macOS.
const BundleID = "com.simtabi.browser-foreman"

// Launcher is the app's executable: it runs the binary beside it with `launch`. A script, so the app needs no second
// program and the binary inside stays the one the release ships.
const Launcher = `#!/bin/sh
# Browser Foreman.app: open the page, starting the server in the background first when it is not running.
exec "$(dirname "$0")/browser-foreman" launch
`

// Bundle describes the app to write.
type Bundle struct {
	Binary  []byte                // the browser-foreman binary (for the Mac: universal, or the build machine's own)
	Version string                // the binary's version, as `browser-foreman version` prints it ("0.3.0", "0.3.0-rc.1")
	Icon    func(size int) []byte // the logo as a PNG of size by size pixels
}

// icnsTypes maps each element of the .icns to its pixel size: the 16 and 32 point icons in lists, the larger ones in
// Finder and the Dock. The same table as go-notifykit's icns.go (v0.1.1).
var icnsTypes = []struct {
	tag  string
	size int
}{
	{"icp4", 16}, {"ic11", 32},
	{"icp5", 32}, {"ic12", 64},
	{"ic07", 128}, {"ic13", 256},
	{"ic08", 256}, {"ic14", 512},
	{"ic09", 512}, {"ic10", 1024},
}

// Write writes the app as dir (a path ending in ".app"), replacing an app already there.
func (b Bundle) Write(dir string) error {
	if filepath.Ext(dir) != ".app" {
		return fmt.Errorf("%s: an app's folder ends in .app", dir)
	}
	if len(b.Binary) == 0 {
		return fmt.Errorf("no binary to put in %s", dir)
	}
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	files := []struct {
		path string
		data []byte
		mode os.FileMode
	}{
		{"Contents/Info.plist", []byte(b.infoPlist()), 0o644},
		{"Contents/MacOS/" + Name, []byte(Launcher), 0o755},
		{"Contents/MacOS/browser-foreman", b.Binary, 0o755},
		{"Contents/Resources/AppIcon.icns", b.icns(), 0o644},
		{"Contents/PkgInfo", []byte("APPL????"), 0o644},
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.data, f.mode); err != nil {
			return err
		}
	}
	return nil
}

// shortVersion is the numeric part of a version ("0.3.0-rc.1" and "v0.3.0" give "0.3.0"), which is what
// CFBundleShortVersionString takes; a development build's describe output gives "0.0.0".
func shortVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return "0.0.0"
	}
	for _, p := range parts {
		if p == "" || strings.Trim(p, "0123456789") != "" {
			return "0.0.0"
		}
	}
	return v
}

func (b Bundle) infoPlist() string {
	esc := html.EscapeString
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>CFBundleName</key><string>` + Name + `</string>
	<key>CFBundleDisplayName</key><string>` + Name + `</string>
	<key>CFBundleIdentifier</key><string>` + BundleID + `</string>
	<key>CFBundleExecutable</key><string>` + Name + `</string>
	<key>CFBundleIconFile</key><string>AppIcon</string>
	<key>CFBundlePackageType</key><string>APPL</string>
	<key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
	<key>CFBundleShortVersionString</key><string>` + shortVersion(b.Version) + `</string>
	<key>CFBundleVersion</key><string>` + esc(strings.TrimPrefix(b.Version, "v")) + `</string>
	<key>LSMinimumSystemVersion</key><string>11.0</string>
	<key>LSUIElement</key><true/>
	<key>NSHumanReadableCopyright</key><string>Copyright © Simtabi LLC</string>
</dict>
</plist>
`
}

// icns is the logo as an .icns file: one PNG element per size in icnsTypes.
func (b Bundle) icns() []byte {
	var body bytes.Buffer
	pngs := map[int][]byte{}
	for _, t := range icnsTypes {
		data, ok := pngs[t.size]
		if !ok {
			data = b.Icon(t.size)
			pngs[t.size] = data
		}
		body.WriteString(t.tag)
		_ = binary.Write(&body, binary.BigEndian, uint32(8+len(data)))
		body.Write(data)
	}
	var out bytes.Buffer
	out.WriteString("icns")
	_ = binary.Write(&out, binary.BigEndian, uint32(8+body.Len()))
	out.Write(body.Bytes())
	return out.Bytes()
}
