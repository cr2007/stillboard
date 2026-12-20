//go:build !windows

package watchdog

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A terminal close or Ctrl-C must not end the child: it has its own session, and it ignores both signals. Each one
// alone would hide a fault in the other, so the signals go to the child itself.
func TestChildLivesThroughSignals(t *testing.T) {
	// Step 1: start the child with its instance lock under a file, so it never reaches the display.
	dir := t.TempDir()
	blocker, logPath := filepath.Join(dir, "blocker"), filepath.Join(dir, "watchdog.log")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", blocker)
	t.Setenv("XDG_CACHE_HOME", blocker)
	cmd := childCmd(os.Args[0], logPath)
	if cmd.SysProcAttr == nil || !cmd.SysProcAttr.Setsid {
		t.Fatal("the child is in the session of the parent")
	}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	// Step 2: send the signals when the child has its log file: it ignores them before that.
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, err := os.Stat(logPath); err == nil {
			break
		}
		if time.Now().After(end) {
			_ = cmd.Process.Kill()
			t.Fatal("no log file in 30 s")
		}
	}
	for _, s := range []syscall.Signal{syscall.SIGHUP, syscall.SIGINT} {
		if err := cmd.Process.Signal(s); err != nil {
			t.Fatal(err)
		}
	}
	// Step 3: end the pipe as a crash does. The child lives, so it handles the crash and logs the lock error.
	_ = in.Close()
	_ = cmd.Wait()
	if got, _ := os.ReadFile(logPath); !strings.Contains(string(got), "watchdog: mkdir") {
		t.Fatalf("the child ended with %v; log %q", cmd.ProcessState, got)
	}
}
