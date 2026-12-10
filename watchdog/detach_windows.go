package watchdog

import "os/exec"

// detach does nothing on Windows: a console close does not end the child.
func detach(*exec.Cmd) {}
