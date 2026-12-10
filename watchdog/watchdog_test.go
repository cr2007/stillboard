package watchdog

import (
	"bytes"
	"errors"
	"io"
	"log"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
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
	fails        int           // how many sends fail first
	sendTime     time.Duration // each send takes this long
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
		Send: func(t time.Time) error {
			time.Sleep(r.sendTime)
			if int(r.sends.Add(1)) <= r.fails {
				return errors.New("not found")
			}
			r.sentAt = t
			return nil
		},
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

// A failed send gets 3 tries, and the log gives the real result.
func TestCrashTriesTheSendThreeTimes(t *testing.T) {
	r := rig{fails: 2}
	if code := Watch(strings.NewReader(""), r.deps(time.Now())); code != 0 || r.sends.Load() != 3 {
		t.Fatalf("code %d, sends %d", code, r.sends.Load())
	}
	if !strings.Contains(r.log.String(), "sent the stop frame") {
		t.Fatalf("log %q", r.log.String())
	}
	r = rig{fails: 1 << 30}
	if code := Watch(strings.NewReader(""), r.deps(time.Now())); code != 1 || r.sends.Load() != 3 {
		t.Fatalf("code %d, sends %d", code, r.sends.Load())
	}
	if l := r.log.String(); strings.Contains(l, "sent the stop frame") || !strings.Contains(l, "not found") {
		t.Fatalf("log %q", l)
	}
}

// The tries stop at Wait.
func TestCrashSendStopsAtWait(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig{fails: 1 << 30, sendTime: 150 * time.Millisecond}
		if code := Watch(strings.NewReader(""), r.deps(time.Now())); code != 1 || r.sends.Load() != 2 {
			t.Fatalf("code %d, sends %d; want 1 and 2", code, r.sends.Load())
		}
	})
}

// In an AppImage the child runs the AppImage file: the mount of the parent can end when the parent dies.
func TestChildPath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("AppImage is Linux only; the paths here are Unix paths")
	}
	exe := func() (string, error) { return "/tmp/.mount_stillbXYZ/usr/bin/stillboard", nil }
	if p, err := childPath("/home/u/stillboard-1.0-x86_64.AppImage", "/tmp/.mount_stillbXYZ", exe); err != nil || p != "/home/u/stillboard-1.0-x86_64.AppImage" {
		t.Fatalf("AppImage: %q %v", p, err)
	}
	if p, err := childPath("", "", exe); err != nil || p != "/tmp/.mount_stillbXYZ/usr/bin/stillboard" {
		t.Fatalf("no AppImage: %q %v", p, err)
	}
	// a deb stillboard started from the terminal of another AppImage gets that image's variables
	deb := func() (string, error) { return "/opt/stillboard/stillboard", nil }
	if p, err := childPath("/home/u/Editor.AppImage", "/tmp/.mount_EditorAB", deb); err != nil || p != "/opt/stillboard/stillboard" {
		t.Fatalf("other AppImage: %q %v", p, err)
	}
	// an unknown program gives its error, not the AppImage: Start then runs with no guard
	bad := func() (string, error) { return "", errors.New("no exe") }
	if p, err := childPath("/home/u/stillboard-1.0-x86_64.AppImage", "/tmp/.mount_stillbXYZ", bad); err == nil || p != "" {
		t.Fatalf("no exe: %q %v", p, err)
	}
}
