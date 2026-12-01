//go:build windows

package cli

import (
	"os"
	"os/exec"
	"syscall"
)

// startDetached starts exe with args detached from the launcher's console, so it keeps running after the launcher
// exits; its output is appended to logPath.
func startDetached(exe string, args []string, logPath string) error {
	log, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer log.Close()
	const detachedProcess = 0x00000008 // DETACHED_PROCESS: no console
	cmd := exec.Command(exe, args...)
	cmd.Stdout, cmd.Stderr = log, log
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP, HideWindow: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
