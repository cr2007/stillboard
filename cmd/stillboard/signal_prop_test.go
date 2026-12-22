package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Class: a quit signal that loses the stop frame or does not quit (see docs/bug-classes.md).
// Rule: for every sequence of up to 3 quit signals, the first starts the stop frame. A later SIGINT or SIGTERM quits
// at once; a later SIGHUP (a terminal close) does not stop the stop frame. The test tries each of the 39 sequences
// on a child process.

func TestSignalSequences(t *testing.T) {
	if os.Getenv("STILLBOARD_SIG_CHILD") == "1" {
		serveChild()
	}
	if runtime.GOOS == "windows" {
		t.Skip("no SIGHUP on Windows")
	}
	sigs := []syscall.Signal{syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP}
	var seqs [][]syscall.Signal
	for n := 1; n <= 3; n++ {
		for k := range 1 << (2 * n) { // base 4 digits; digit 3 is not a signal
			var seq []syscall.Signal
			for i := range n {
				if d := k >> (2 * i) & 3; d < 3 {
					seq = append(seq, sigs[d])
				}
			}
			if len(seq) == n {
				seqs = append(seqs, seq)
			}
		}
	}
	for _, seq := range seqs {
		t.Run(fmt.Sprint(seq), func(t *testing.T) {
			t.Parallel()
			cmd, out, in := startChild(t, "TestSignalSequences", "STILLBOARD_SIG_CHILD")
			quitNow := false
			for i, s := range seq {
				if err := cmd.Process.Signal(s); err != nil && !errors.Is(err, os.ErrProcessDone) {
					t.Fatal(err)
				}
				quitNow = quitNow || i > 0 && s != syscall.SIGHUP
				if i == 0 { // Unix merges two pending signals of one kind: the next goes only after the child took this one
					waitOutput(t, cmd, out, "stopping")
				}
				time.Sleep(80 * time.Millisecond)
			}
			// A quit at once must end the child while the stop frame still runs: the signal can take long on a slow
			// runner, so only a sequence with no quit ends the stop frame.
			if !quitNow {
				in.Close()
			}
			err := waitExit(t, cmd, out)
			var ee *exec.ExitError
			signaled := errors.As(err, &ee) && ee.Sys().(syscall.WaitStatus).Signaled()
			sent := strings.Contains(out.String(), "stop frame sent")
			if quitNow && (!signaled || sent) || !quitNow && (err != nil || !sent) {
				t.Fatalf("exit %v, output %q; want quit at once %v", err, out.String(), quitNow)
			}
		})
	}
}
