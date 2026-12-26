package watchdog

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/lock"
)

// TestMain lets the test binary act as the child: [Start] runs the binary of the parent with "watchdog" first.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "watchdog" {
		os.Exit(Main(os.Args[2:]))
	}
	os.Exit(m.Run())
}

// A real child reads the pipe from [Start]. When the pipe closes with no "ok", it logs the crash handling to
// its log file. The cache folder of the child is under a file, so the instance lock fails and the child never
// reaches the display: no Bluetooth is used.
func TestStartChildHandlesAClosedPipe(t *testing.T) {
	dir := t.TempDir()
	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"HOME", "XDG_CACHE_HOME", "LocalAppData"} { // the cache folder on each system
		t.Setenv(k, blocker)
	}
	t.Setenv("APPIMAGE", "")
	t.Setenv("APPDIR", "")
	logPath := filepath.Join(dir, "watchdog.log")
	var parentLog bytes.Buffer
	g := Start(log.New(&parentLog, "", 0), logPath)
	if g == nil {
		t.Fatalf("no guard: %s", parentLog.String())
	}
	if err := g.in.Close(); err != nil { // a crash: the pipe closes with no "ok"
		t.Fatal(err)
	}
	end := time.Now().Add(30 * time.Second)
	for {
		got, _ := os.ReadFile(logPath)
		if strings.Contains(string(got), "watchdog: mkdir") {
			break
		}
		if time.Now().After(end) {
			t.Fatalf("the child logged no lock error in 30 s; log: %q", got)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// A send that hangs must not keep the child, and so the instance lock: it exits 5 s after Wait.
func TestHungSendEnds(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var code atomic.Int32
		exit = func(c int) { code.Store(int32(c)) }
		defer func() { exit = os.Exit }()
		realDeps(log.New(io.Discard, "", 0), "", "").OnCrash()
		time.Sleep(Wait)
		synctest.Wait()
		if code.Load() != 0 {
			t.Fatal("the child exits before the end of Wait")
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if code.Load() != 1 {
			t.Fatalf("exit code %d 65 s after the crash, want 1", code.Load())
		}
	})
}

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

// A failed send gets a new try 5 s after it until Wait ends, for example while another program has the display. The log
// gives the real result.
func TestCrashTriesUntilWait(t *testing.T) {
	for _, tc := range []struct{ fails, code, sends int }{{3, 0, 4}, {1 << 30, 1, 7}} {
		synctest.Test(t, func(t *testing.T) {
			r := rig{fails: tc.fails, sendTime: 4 * time.Second} // tries at 0, 9, 18, ... 54 s
			d := r.deps(time.Now())
			d.Wait = Wait
			if code := Watch(strings.NewReader(""), d); code != tc.code || int(r.sends.Load()) != tc.sends {
				t.Fatalf("code %d, sends %d; want %d and %d", code, r.sends.Load(), tc.code, tc.sends)
			}
			l := r.log.String()
			if strings.Contains(l, "sent the stop frame") != (tc.code == 0) || strings.Contains(l, "not found") != (tc.code == 1) {
				t.Fatalf("log %q", l)
			}
		})
	}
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

// A sleeping panel cannot take the stop frame: the child tries once, and does not wait out its time.
func TestCrashAsleepTriesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := rig{fails: 1 << 30}
		d := r.deps(time.Now())
		d.Wait = Wait
		send := d.Send
		d.Send = func(at time.Time) error { _ = send(at); return display.ErrAsleep }
		from := time.Now()
		if code := Watch(strings.NewReader(""), d); code != 1 || r.sends.Load() != 1 || time.Since(from) != 0 {
			t.Fatalf("code %d, %d sends after %v; want 1, 1, 0s", code, r.sends.Load(), time.Since(from))
		}
	})
}

func TestParseArgs(t *testing.T) {
	if p, err := parseArgs(nil); err != nil || p != "" {
		t.Fatalf("%q %v", p, err)
	}
	if p, err := parseArgs([]string{"-log", "/x.log"}); err != nil || p != "/x.log" {
		t.Fatalf("%q %v", p, err)
	}
	if p, err := parseArgs([]string{"-log", ""}); err != nil || p != "" { // Start with no log file
		t.Fatalf("%q %v", p, err)
	}
	if _, err := parseArgs([]string{"-bad"}); err == nil {
		t.Fatal("want an error")
	}
}
