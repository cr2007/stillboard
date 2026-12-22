//go:build linux && runchild

package app

// The child side of the tests of [Run]. The parent test builds this package with the tag runchild and the fake MyGo
// backend of testdata/mygo_fake.go.txt, then runs the binary once for each case. The case is in SB_CASE. The binary uses the
// fake MyGo backend and a fake display: no window, no Bluetooth.

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	devconfig "github.com/cr2007/go-opendisplay/config"
	"github.com/cr2007/stillboard/buttons"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/lock"
	"github.com/cr2007/stillboard/loop"
	"github.com/egoist/mygo"
)

// fakeDisplay is a display whose Send takes sendFor, or never ends when hang is set.
type fakeDisplay struct {
	mu      sync.Mutex
	sendFor time.Duration
	hang    bool
	size    display.Size
	sends   int
}

func (d *fakeDisplay) Name() string                           { return "Board1A2B" }
func (d *fakeDisplay) Address() string                        { return "fake" }
func (d *fakeDisplay) Chirp(context.Context) error            { return nil }
func (d *fakeDisplay) SetVolume(context.Context, int) error   { return nil }
func (d *fakeDisplay) Size() display.Size                     { return d.size }
func (d *fakeDisplay) Close() error                           { return nil }
func (d *fakeDisplay) Buttons() <-chan buttons.Report         { return nil }
func (d *fakeDisplay) ButtonInputs() []devconfig.BinaryInputs { return nil }
func (d *fakeDisplay) Poll() error                            { return nil }

func (d *fakeDisplay) Send(context.Context, display.Frame, display.SendOptions) (display.Sent, error) {
	d.mu.Lock()
	d.sends++
	hang, wait := d.hang, d.sendFor
	d.mu.Unlock()
	if hang {
		select {} // the library Update ignores ctx
	}
	time.Sleep(wait)
	return display.Sent{Refresh: opendisplay.UpdatedFull}, nil
}

func (d *fakeDisplay) count() int { d.mu.Lock(); defer d.mu.Unlock(); return d.sends }

func say(f string, a ...any) { fmt.Fprintf(os.Stdout, f+"\n", a...) }

// until waits up to 20 s for ok and reports it: a slow runner (emulated linux arm) takes seconds for a step.
func until(ok func() bool) bool {
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// TestMain runs the case of SB_CASE, or is the watchdog child that [watchdog.Start] makes.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "watchdog" { // report the end of the pipe, and hold the lock as Watch does
		b, _ := io.ReadAll(os.Stdin)
		fmt.Fprintf(os.Stderr, "WATCHDOG pipe ended with %q\n", b)
		if hold := os.Getenv("SB_WATCHDOG_HOLDS"); hold != "" && string(b) != "ok" {
			p, _ := lock.InstancePath()
			rel, err := lock.Try(p)
			fmt.Fprintf(os.Stderr, "WATCHDOG holds the lock: %v\n", err)
			until(func() bool { _, err := os.Stat(hold); return err == nil }) // the parent makes this file
			if err == nil {
				rel()
			}
		}
		os.Exit(0)
	}
	if c := os.Getenv("SB_CASE"); c != "" {
		runCase(c)
	}
	os.Exit(m.Run())
}

// runCase runs [Run] with the script of the case beside it.
func runCase(name string) {
	if gen := os.Getenv("SB_GEN"); gen != "" { // a file: it exists from the first start on, so a relaunch shows
		if _, err := os.Stat(gen); err == nil {
			say("RELAUNCHED")
			os.Exit(0)
		}
		_ = os.WriteFile(gen, nil, 0o600)
	}
	fb := mygo.UseFake()
	mygo.App.SetName("stillboard-run-test")
	mygo.OnMessage(func(msg string) { say("dialog: %s", msg) })
	d := &fakeDisplay{size: display.DefaultSize, sendFor: 300 * time.Millisecond}
	newDisplay = func(string, string) loop.Display { return d }
	stopWait = 2 * time.Second
	lockWait = 10 * time.Second
	started := func() { // the tray is the last part that Run makes
		if !until(func() bool { return len(fb.TrayStates()) > 0 }) {
			say("the app did not start")
			os.Exit(3)
		}
		mygo.RunOnMain(func() {}) // after the end of that start
	}
	click := func(label string) { // a click of a tray item runs on the main thread
		for _, it := range fb.TrayStates()[0].Menu.Items {
			if it.Label == label {
				mygo.RunOnMain(func() { mygo.ClickMenuItem(it.ID) })
			}
		}
	}
	state := func() string {
		w := fb.Windows()[0]
		return fmt.Sprintf("visible %v closed %v", w.IsVisible(), w.IsClosed())
	}
	sleep := func(ms int) { time.Sleep(time.Duration(ms) * time.Millisecond) }
	script := map[string]func(){
		"idle": func() { started(); say("APP READY") }, // the parent sends its signals only now
		"quit": func() {
			sleep(500)
			click("Send now")
			sleep(700)
			click("Quit")
			sleep(100)
			say("after Quit: %s", state())
			mygo.RunOnMain(func() { say("close while stopping closes: %v", fb.Windows()[0].UserClose()) })
		},
		"stopwait": func() {
			d.hang = true
			stopWait = 4 * time.Second
			sleep(500)
			click("Send now")
			sleep(300)
			click("Quit")
		},
		"slowstop": func() { d.sendFor = 3 * time.Second; stopWait = 8 * time.Second; sleep(500); click("Quit") },
		"close": func() {
			sleep(500)
			mygo.RunOnMain(func() { say("close while running closes: %v", fb.Windows()[0].UserClose()) })
			say("after close: %s", state())
			sleep(2500) // the parent starts a second copy
			say("after second start: %s", state())
			click("Quit")
		},
		"second": func() { started(); say("second start runs"); click("Quit") },
		"loopdead": func() {
			d.size.Scheme = 3 // not monochrome
			sleep(500)
			click("Send now")
			sleep(500)
			st := runService.Status()
			say("status link %s error %q", st.Link, st.Error)
			click("Quit")
		},
		"tray": func() {
			sleep(300)
			var labels []string
			for _, it := range fb.TrayStates()[0].Menu.Items {
				labels = append(labels, it.Label)
			}
			say("tray %q enabled %v", labels, fb.TrayStates()[0].Menu.Items[0].Enabled)
			click("Quit")
		},
		"navigate": func() {
			sleep(300)
			mygo.RunOnMain(func() {
				say("own page agrees: %v", mygo.NavigateTo("mygo://localhost/x"))
				say("other site agrees: %v", mygo.NavigateTo("https://other.example/"))
				say("new window opens: %v", mygo.OpenWindowFrom("https://other.example/"))
			})
			click("Quit")
		},
		"folders": func() {
			sleep(300)
			p, _ := config.Path()
			logs, _ := mygo.App.Path(mygo.PathLogs)
			for _, f := range []string{filepath.Dir(p), logs, filepath.Join(logs, "crash.log")} {
				if st, err := os.Stat(f); err == nil {
					say("mode %s %v", filepath.Base(f), st.Mode().Perm())
				}
			}
			say("runtime dir %q", os.Getenv("XDG_RUNTIME_DIR"))
			click("Quit")
		},
		"pagecrash": func() {
			sleep(500)
			before := mygo.PageLoads()
			mygo.RunOnMain(mygo.RenderGone)
			sleep(300)
			say("page loads after the crash: %v", mygo.PageLoads() > before)
			click("Quit")
		},
		"lockbusy": func() {
			p, _ := lock.InstancePath()
			rel, err := lock.Try(p)
			say("test holds the lock: %v", err)
			_ = rel // held until the process ends
		},
		"deadlock": func() {
			sleep(500)
			s := runService
			c := s.Config()
			c.App.Theme = "dark"
			started, saving, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			go mygo.RunOnMain(func() { // a tray click that comes while SaveConfig changes the theme
				close(started)
				<-saving
				sleep(200)
				_ = s.SendNow()
				close(done)
			})
			<-started
			close(saving)
			go func() { _ = s.SaveConfig(c, s.ConfigRev()) }()
			select {
			case <-done:
				say("NO DEADLOCK")
			case <-time.After(5 * time.Second):
				say("DEADLOCK")
			}
			os.Exit(0)
		},
		"stuckloop": func() { fb.IgnoresQuit = true; sleep(500); click("Quit") },
		"themeedit": func() {
			sleep(500)
			p, _ := config.Path()
			_ = os.WriteFile(p, []byte(`{"app":{"theme":"dark"}}`), 0o600)
			click("Send now") // a pass: the loop reads the file
			sleep(700)
			say("theme after the hand edit: %s", mygo.Theme.Source())
			click("Quit")
		},
	}
	if f := script[name]; f != nil {
		go f()
	} else {
		say("no case %q", name)
		os.Exit(3)
	}
	code := Run(os.Stderr)
	say("Run returned %d, sends %d", code, d.count())
	os.Exit(code)
}
