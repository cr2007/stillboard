//go:build !windows

package main

import (
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// "stillboard run 2>&1 | tee run.log" and Ctrl-C: the signal goes to the whole group, so tee ends first. The stop
// frame must still go out.
func TestServeBrokenStderr(t *testing.T) {
	if os.Getenv("STILLBOARD_PIPE_CHILD") == "1" {
		serveChild() // stdin is empty: the stop frame ends at once
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestServeBrokenStderr$")
	cmd.Env = append(os.Environ(), "STILLBOARD_PIPE_CHILD=1")
	out := &syncBuf{}
	cmd.Stdout, cmd.Stderr = out, w
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	waitOutput(t, cmd, out, "ready")
	r.Close() // tee ended
	_ = cmd.Process.Signal(syscall.SIGINT)
	if err := waitExit(t, cmd, out); err != nil || !strings.Contains(out.String(), "stop frame sent") {
		t.Fatalf("exit %v, output %q; want exit 0 and the stop frame", err, out.String())
	}
}

// "nohup stillboard run" ignores SIGHUP: run must not take it as a quit signal (A49). Without nohup it must, so
// that a terminal close sends the stop frame. No t.Parallel: it changes the signal state of the test process.
func TestSignalsNohup(t *testing.T) {
	catch := func() { // Notify makes the signal caught again; Reset does not undo Ignore
		c := make(chan os.Signal, 1)
		signal.Notify(c, syscall.SIGHUP)
		signal.Stop(c)
	}
	catch() // a CI runner starts with SIGHUP ignored
	if !slices.Contains(signals(), os.Signal(syscall.SIGHUP)) {
		t.Error("run does not quit at SIGHUP")
	}
	signal.Ignore(syscall.SIGHUP)
	defer catch()
	if slices.Contains(signals(), os.Signal(syscall.SIGHUP)) {
		t.Error("run quits at SIGHUP although nohup ignored it")
	}
}
