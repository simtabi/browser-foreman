//go:build unix

package cli

import (
	"os"
	"os/exec"
	"syscall"
)

// startDetached starts exe with args in a session of its own, so it keeps running after the launcher (and the app
// that ran it) exits; its output is appended to logPath.
func startDetached(exe string, args []string, logPath string) error {
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
