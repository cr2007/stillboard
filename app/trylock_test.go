package app

import (
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cr2007/stillboard/lock"
)

// A busy instance lock gets the wait only while the crash watchdog holds it (A31).
func TestTryLock(t *testing.T) {
	old := lockWait
	lockWait = time.Second
	t.Cleanup(func() { lockWait = old })
	path := filepath.Join(t.TempDir(), "instance.lock")
	hold, err := lock.Try(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		holder   string
		min, max time.Duration
	}{
		{"run", 0, 900 * time.Millisecond},         // another copy: refused after the second look
		{"watchdog", time.Second, 3 * time.Second}, // the watchdog: the whole wait
	} {
		if err := os.WriteFile(path+".holder", []byte(c.holder), 0o600); err != nil {
			t.Fatal(err)
		}
		begin := time.Now()
		if _, err := tryLock(path, log.New(io.Discard, "", 0)); !errors.Is(err, lock.ErrBusy) {
			t.Fatalf("holder %s: %v, want ErrBusy", c.holder, err)
		}
		if d := time.Since(begin); d < c.min || d > c.max {
			t.Errorf("holder %s: waited %v, want %v to %v", c.holder, d, c.min, c.max)
		}
	}
	hold()
	release, err := tryLock(path, log.New(io.Discard, "", 0))
	if err != nil {
		t.Fatalf("free lock: %v", err)
	}
	release()
}
