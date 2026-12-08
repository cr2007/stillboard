package watchdog

import (
	"bytes"
	"io"
	"log"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/cr2007/stillboard/lock"
)

// rig counts the sends and the lock takes. busy is how many lock tries fail first.
type rig struct {
	busy         int
	tries, sends atomic.Int32
	released     atomic.Bool
	sentAt       time.Time
	log          bytes.Buffer
	crashes      atomic.Int32
	lockErr      error
}

func (r *rig) deps(at time.Time) Deps {
	return Deps{
		Lock: func() (func(), error) {
			if int(r.tries.Add(1)) <= r.busy {
				return nil, lock.ErrBusy
			}
			if r.lockErr != nil {
				return nil, r.lockErr
			}
			return func() { r.released.Store(true) }, nil
		},
		Send:    func(t time.Time) { r.sends.Add(1); r.sentAt = t },
		Log:     log.New(&r.log, "", 0),
		Now:     func() time.Time { return at },
		OnCrash: func() { r.crashes.Add(1) },
		Poll:    time.Millisecond,
		Wait:    200 * time.Millisecond,
	}
}

func TestCleanQuitSendsNothing(t *testing.T) {
	var r rig
	pr, pw := io.Pipe()
	g := &Guard{pw}
	go g.Done()
	if code := Watch(pr, r.deps(time.Now())); code != 0 {
		t.Fatalf("code %d", code)
	}
	if r.sends.Load() != 0 || r.tries.Load() != 0 || r.crashes.Load() != 0 {
		t.Fatalf("sends %d, lock tries %d, crashes %d; want none", r.sends.Load(), r.tries.Load(), r.crashes.Load())
	}
}

func TestNilGuardDone(t *testing.T) { (*Guard)(nil).Done() }

func TestCrashSendsOnceWithCrashTime(t *testing.T) {
	for name, in := range map[string]string{"closed at once": "", "closed early": "o", "wrong word": "no"} {
		t.Run(name, func(t *testing.T) {
			var r rig
			at := time.Date(2026, 12, 8, 14, 5, 0, 0, time.UTC)
			if code := Watch(strings.NewReader(in), r.deps(at)); code != 0 {
				t.Fatalf("code %d", code)
			}
			if r.sends.Load() != 1 || !r.sentAt.Equal(at) || !r.released.Load() {
				t.Fatalf("sends %d at %v, released %v", r.sends.Load(), r.sentAt, r.released.Load())
			}
			if !strings.Contains(r.log.String(), "14:05") || strings.Count(r.log.String(), "\n") != 1 {
				t.Fatalf("log: %q", r.log.String())
			}
		})
	}
}

func TestCrashWaitsForTheInstanceLock(t *testing.T) {
	r := rig{busy: 5}
	if code := Watch(strings.NewReader(""), r.deps(time.Now())); code != 0 {
		t.Fatalf("code %d", code)
	}
	if r.tries.Load() != 6 || r.sends.Load() != 1 {
		t.Fatalf("tries %d, sends %d; want 6 and 1", r.tries.Load(), r.sends.Load())
	}
}

func TestCrashGivesUpWhenTheLockStaysBusy(t *testing.T) {
	r := rig{busy: 1 << 30}
	if code := Watch(strings.NewReader(""), r.deps(time.Now())); code != 1 {
		t.Fatalf("code %d", code)
	}
	if r.sends.Load() != 0 || !strings.Contains(r.log.String(), "no stop frame") {
		t.Fatalf("sends %d, log %q", r.sends.Load(), r.log.String())
	}
}

func TestCrashStopsOnLockError(t *testing.T) {
	r := rig{lockErr: io.ErrClosedPipe}
	if code := Watch(strings.NewReader(""), r.deps(time.Now())); code != 1 || r.sends.Load() != 0 {
		t.Fatalf("code %d, sends %d", code, r.sends.Load())
	}
}
