// Package atomicfile writes a file so that it is never seen half written, and is on disk before it replaces the old
// one: a crash or a power cut leaves either the old file or the new, never an empty or torn one.
package atomicfile

import (
	"os"
	"path/filepath"
)

// Write replaces path with b. The bytes go to a temporary file of its own in the same folder (two writers never share
// one), are synced to disk, and the file is then renamed over path, with perm, and the folder synced so the rename is
// on disk too. A symbolic link at path stays a link: the file it points to is the one replaced.
func Write(path string, b []byte, perm os.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // a no-op once renamed
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil {
		_ = d.Sync() // not every system can sync a folder (Windows cannot); the file itself is already on disk
		d.Close()
	}
	return nil
}
