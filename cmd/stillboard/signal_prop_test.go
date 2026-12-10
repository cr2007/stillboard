package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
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
		ctx, stop := signal.NotifyContext(context.Background(), quitSignals...)
		defer stop()
		os.Stdout.WriteString("ready\n")
		os.Exit(serve(ctx, stop, log.New(os.Stderr, "", 0), 10*time.Second, os.Exit, func() error {
			<-ctx.Done()
			// The stop frame. A loaded CI runner can start the stop hook late, so the frame must outlast that delay.
			time.Sleep(3 * time.Second)
			os.Stdout.WriteString("stop frame sent\n")
			return nil
		}))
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
			cmd := exec.Command(os.Args[0], "-test.run=^TestSignalSequences$")
			cmd.Env = append(os.Environ(), "STILLBOARD_SIG_CHILD=1")
			var out syncBuf
			cmd.Stdout, cmd.Stderr = &out, &out
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), "ready"); {
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					t.Fatalf("the child is not ready after 30 s; output %q", out.String())
				}
				time.Sleep(10 * time.Millisecond)
			}
			quitNow := false
			for i, s := range seq {
				if err := cmd.Process.Signal(s); err != nil && !errors.Is(err, os.ErrProcessDone) {
					t.Fatal(err)
				}
				quitNow = quitNow || i > 0 && s != syscall.SIGHUP
				if i == 0 { // Unix merges two pending signals of one kind: the next goes only after the child took this one
					for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), "stopping"); {
						if time.Now().After(deadline) {
							_ = cmd.Process.Kill()
							t.Fatalf("the child did not start the stop frame after 30 s; output %q", out.String())
						}
						time.Sleep(5 * time.Millisecond)
					}
				}
				time.Sleep(80 * time.Millisecond)
			}
			done := make(chan error, 1)
			go func() { done <- cmd.Wait() }()
			var err error
			select {
			case err = <-done:
			case <-time.After(30 * time.Second):
				_ = cmd.Process.Kill()
				t.Fatalf("the child did not end 30 s after the signals; output %q", out.String())
			}
			var ee *exec.ExitError
			signaled := errors.As(err, &ee) && ee.Sys().(syscall.WaitStatus).Signaled()
			sent := strings.Contains(out.String(), "stop frame sent")
			if quitNow && (!signaled || sent) || !quitNow && (err != nil || !sent) {
				t.Fatalf("exit %v, output %q; want quit at once %v", err, out.String(), quitNow)
			}
		})
	}
}
