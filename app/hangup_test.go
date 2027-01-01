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
	hangup := func() {
		if err := syscall.Kill(syscall.Getpid(), syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
	}
	hangup()
	select {
	case <-quits:
	case <-time.After(10 * time.Second):
		t.Fatal("no quit after the first SIGHUP")
	}
	hangup()
	time.Sleep(100 * time.Millisecond) // time for a second quit, or for the kill
	if len(quits) != 0 {
		t.Fatal("the second SIGHUP quits again")
	}
}
