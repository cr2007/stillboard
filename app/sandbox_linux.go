//go:build linux

package app

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// runBwrap runs bwrap with args and returns its stderr. A test replaces it.
var runBwrap = func(ctx context.Context, bin string, args ...string) (string, error) {
	var out strings.Builder
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Stderr = &out
	err := cmd.Run()
	return out.String(), err
}

// sandboxProblem returns a message when WebKitGTK cannot start its bwrap sandbox, else "".
// Ubuntu 24.04 blocks user namespaces for a program without an AppArmor profile.
func sandboxProblem() string {
	// Step 1: skip the check when the sandbox is off or bwrap is missing.
	if os.Getenv("WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS") != "" {
		return ""
	}
	bin, err := exec.LookPath("bwrap")
	if err != nil {
		return ""
	}
	// Step 2: start a user namespace as WebKitGTK does. Only a refused namespace is a problem.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	out, err := runBwrap(ctx, bin, "--unshare-user", "--ro-bind", "/", "/", "true")
	if err == nil {
		return ""
	}
	if !strings.Contains(out, "setting up uid map") && !strings.Contains(out, "Operation not permitted") &&
		!strings.Contains(out, "Permission denied") {
		return ""
	}
	// Step 3: give the fixes, with the path of this program for an AppArmor profile.
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	} else if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return fmt.Sprintf(`WebKitGTK cannot start its sandbox: the system blocks user namespaces for this program.
Fix it in one of these ways:
  1. Install the .deb package. It adds an AppArmor profile.
  2. Add an AppArmor profile with "userns," for this file: %s
  3. Start with WEBKIT_DISABLE_SANDBOX_THIS_IS_DANGEROUS=1. This turns the sandbox off: a bug in the page can
     then run code with your rights. Use it only for a test.`, exe)
}
