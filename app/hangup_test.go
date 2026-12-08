//go:build !windows

package app

import (
	"syscall"
	"testing"
	"time"
)

// A terminal close sends SIGHUP twice: the first quits the app, the second does not kill it.
func TestQuitOnHangup(t *testing.T) {
	quits := make(chan struct{}, 2)
	quitOnHangup(func() { quits <- struct{}{} })
	for range 2 {
		if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	if len(quits) != 1 {
		t.Fatalf("%d quits, want 1", len(quits))
	}
}
