//go:build !windows

package watchdog

import (
	"os/exec"
	"syscall"
)

// detach puts the child in its own session: a terminal close sends it no SIGHUP.
func detach(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }
