//go:build unix

package store

import (
	"os"
	"syscall"
)

// lockFile holds f exclusively until unlockFile, across processes.
func lockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_EX) }

func unlockFile(f *os.File) error { return syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
