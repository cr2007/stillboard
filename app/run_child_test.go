//go:build linux && runchild

package app

// The child side of the tests of [Run]. The parent test builds this package with the tag runchild and the fake MyGo
// backend of testdata/mygo_fake.go.txt, then runs the binary once for each case. The case is in SB_CASE. The binary uses the
// fake MyGo backend and a fake display: no window, no Bluetooth.

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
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

// fakeDisplay is a [loop.Display] with no Bluetooth that counts its sends.
type fakeDisplay struct {
	mu    sync.Mutex
	hold  chan struct{} // set by holdSends
	size  display.Size
	sends int
}

// busyLock keeps the lock of the "lockbusy" case: the garbage collector closes the file of a lock that nothing keeps.
var busyLock func()

func (d *fakeDisplay) Name() string                           { return "Board1A2B" }
func (d *fakeDisplay) Address() string                        { return "fake" }
func (d *fakeDisplay) Chirp(context.Context) error            { return nil }
func (d *fakeDisplay) SetVolume(context.Context, int) error   { return nil }
func (d *fakeDisplay) Size() display.Size                     { return d.size }
func (d *fakeDisplay) Close() error                           { return nil }
func (d *fakeDisplay) Buttons() <-chan buttons.Report         { return nil }
func (d *fakeDisplay) ButtonInputs() []devconfig.BinaryInputs { return nil }
func (d *fakeDisplay) Poll() error                            { return nil }
func (d *fakeDisplay) Awake() bool                            { return true }
func (d *fakeDisplay) SleepTime() time.Duration               { return 0 }
func (d *fakeDisplay) Rebooted() bool                         { return false }
func (d *fakeDisplay) SetSleepGate(bool)                      {}
func (d *fakeDisplay) Warm(context.Context, time.Time) error  { return nil }

// Send counts the send and takes 300 ms. After [fakeDisplay.holdSends], it then waits for the release.
func (d *fakeDisplay) Send(context.Context, display.Frame, display.SendOptions) (display.Sent, error) {
	d.mu.Lock()
	d.sends++
	hold := d.hold
	d.mu.Unlock()
	time.Sleep(300 * time.Millisecond)
	if hold != nil {
		<-hold // the library Update ignores ctx
	}
	return display.Sent{Refresh: opendisplay.UpdatedFull}, nil
}

func (d *fakeDisplay) count() int { d.mu.Lock(); defer d.mu.Unlock(); return d.sends }

// holdSends holds each later send until release is called. With no release, the send hangs.
func (d *fakeDisplay) holdSends() (release func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	c := make(chan struct{})
	d.hold = c
	return func() { close(c) }
}

func say(f string, a ...any) { fmt.Fprintf(os.Stdout, f+"\n", a...) }

// until waits up to 20 s for done and reports whether it came. A slow runner (emulated linux arm) takes seconds
// for a step.
func until(done func() bool) bool {
	for end := time.Now().Add(20 * time.Second); !done(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// serveAgent is a tuios at the socket path with one agent, in the state that set gives.
func serveAgent(path string) (set func(state string), err error) {
	if err := os.Chmod(filepath.Dir(path), 0o700); err != nil { // the client refuses a folder that others can read
		return nil, err
	}
	ln, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	var state atomic.Value
	state.Store("idle")
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = bufio.NewReader(c).ReadBytes('\n')
			fmt.Fprintf(c, `{"id":1,"result":{"agents":[{"window_id":"w","state":%q}]}}`+"\n", state.Load())
			c.Close()
		}
	}()
	return func(s string) { state.Store(s) }, nil
}

// TestMain runs the case of SB_CASE, or is the watchdog child that [watchdog.Start] makes.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "watchdog" { // report the end of the pipe, and hold the lock as Watch does
		b, _ := io.ReadAll(os.Stdin)
		fmt.Fprintf(os.Stderr, "WATCHDOG pipe ended with %q\n", b)
		if release := os.Getenv("SB_WATCHDOG_HOLDS"); release != "" && string(b) != "ok" {
			p, _ := lock.InstancePath()
			rel, err := lock.Try(p)
			fmt.Fprintf(os.Stderr, "WATCHDOG holds the lock: %v\n", err)
			until(func() bool { _, err := os.Stat(release); return err == nil }) // the parent makes this file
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

// runCase runs [Run] with the script of the case beside it. A script waits for an event, not for a fixed time.
func runCase(name string) {
	// Step 1: stop at a relaunch, and set the fake backend and the fake display.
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
	d := &fakeDisplay{size: display.DefaultSize}
	newDisplay = func(string, string) loop.Display { return d }
	stopWait = 2 * time.Second
	lockWait = 10 * time.Second
	// Step 2: make the helpers of the scripts.
	came := make(chan struct{}, 1)
	mygo.App.OnSecondInstance(func([]string, string) { came <- struct{}{} })
	waitSecond := func() { // a second start, and the end of all its handlers: those of the script and of Run
		select {
		case <-came:
		case <-time.After(20 * time.Second):
		}
		mygo.RunOnMain(func() {})
	}
	started := func() { // Run makes the tray near the end of its start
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
		mygo.RunOnMain(func() {}) // after the work that the click posted, for example the quit
	}
	state := func() string {
		w := fb.Windows()[0]
		return fmt.Sprintf("visible %v closed %v", w.IsVisible(), w.IsClosed())
	}
	// Step 3: the script of each case.
	script := map[string]func(){
		"idle": func() { started(); say("APP READY") }, // the parent sends its signals only now
		"quit": func() {
			stopWait = 20 * time.Second // the checks run while the stop frame is held
			started()
			click("Send now")
			until(func() bool { return runService.Status().Link == "connected" }) // the send ended
			release := d.holdSends()
			click("Quit")
			until(func() bool { return d.count() == 2 }) // the stop frame runs
			say("after Quit: %s", state())
			mygo.RunOnMain(func() { say("close while stopping closes: %v", fb.Windows()[0].UserClose()) })
			release()
		},
		"stopwait": func() {
			d.holdSends() // no release: the send hangs
			stopWait = 4 * time.Second
			started()
			click("Send now")
			until(func() bool { return d.count() == 1 }) // the hung send runs
			click("Quit")
			say("APP STOPPING")
		},
		"slowstop": func() {
			release := d.holdSends()
			stopWait = 20 * time.Second
			started()
			click("Quit")
			until(func() bool { return d.count() == 1 }) // the stop frame runs
			say("APP STOPPING")
			waitSecond()
			release()
		},
		"close": func() {
			started()
			mygo.RunOnMain(func() { say("close while running closes: %v", fb.Windows()[0].UserClose()) })
			say("after close: %s", state())
			waitSecond() // the parent starts a second copy
			say("after second start: %s", state())
			click("Quit")
		},
		"second": func() { started(); say("second start runs"); click("Quit") },
		"loopdead": func() {
			d.size.Scheme = 3 // not monochrome
			started()
			click("Send now")
			until(func() bool { return runService.Status().Link == "failed" })
			st := runService.Status()
			say("status link %s error %q", st.Link, st.Error)
			until(func() bool { return fb.TrayStates()[0].ToolTip == trayTips["nodisplay"] })
			say("tray tip %q", fb.TrayStates()[0].ToolTip)
			click("Quit")
		},
		"tray": func() {
			started()
			items := fb.TrayStates()[0].Menu.Items
			var labels []string
			for _, it := range items {
				labels = append(labels, it.Label)
			}
			say("tray %q enabled %v", labels, items[0].Enabled)
			click("Quit")
		},
		"trayneeds": func() {
			started()
			set, err := serveAgent(os.Getenv("TUIOS_SOCKET"))
			say("agent server: %v", err)
			menuText := func() string { // the newest text of the first menu item
				if up := fb.MenuUpdates(); len(up) > 0 {
					return up[len(up)-1].Label
				}
				return ""
			}
			for _, s := range [][2]string{{"working", "working"}, {"needs_input", "needs"}} {
				set(s[0])
				mygo.RunOnMain(func() {
					_ = runService.SendNow() // a pass: it reads the agents, then the tray waits for this thread
					time.Sleep(300 * time.Millisecond)
					_ = runService.SendNow() // a click must not wait for the loop: that is a deadlock
				})
				want, _ := trayIcons.ReadFile("tray/" + s[1] + ".png")
				until(func() bool { return menuText() == trayTips[s[1]] }) // the app sets it last
				tray := fb.TrayStates()[0]
				say("tray %s: picture %v tip %q menu %q", s[1], bytes.Equal(tray.Image, want), tray.ToolTip, menuText())
			}
			click("Quit")
		},
		"navigate": func() {
			started()
			mygo.RunOnMain(func() {
				say("own page agrees: %v", mygo.NavigateTo("mygo://localhost/x"))
				say("other site agrees: %v", mygo.NavigateTo("https://other.example/"))
				say("new window opens: %v", mygo.OpenWindowFrom("https://other.example/"))
			})
			click("Quit")
		},
		"folders": func() {
			started()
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
			started()
			before := mygo.PageLoads()
			mygo.RunOnMain(mygo.RenderGone)
			say("page loads after the crash: %v", until(func() bool { return mygo.PageLoads() > before }))
			click("Quit")
		},
		"lockbusy": func() {
			p, _ := lock.InstancePath()
			rel, err := lock.Try(p)
			say("test holds the lock: %v", err)
			busyLock = rel
		},
		"deadlock": func() {
			started()
			s := runService
			c := s.Config()
			c.App.Theme = "dark"
			entered, saving, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
			go mygo.RunOnMain(func() { // a tray click that comes while SaveConfig changes the theme
				close(entered)
				<-saving
				p, _ := config.Path()
				until(func() bool { b, _ := os.ReadFile(p); return strings.Contains(string(b), "dark") })
				time.Sleep(200 * time.Millisecond) // the save wrote the file: it now asks the main thread for the theme
				_ = s.SendNow()
				close(done)
			})
			<-entered
			close(saving)
			go func() { _ = s.SaveConfig(c, s.ConfigRev()) }()
			select {
			case <-done:
				say("NO DEADLOCK")
			case <-time.After(10 * time.Second):
				say("DEADLOCK")
			}
			os.Exit(0)
		},
		"stuckloop": func() { fb.IgnoresQuit = true; started(); click("Quit") },
		"themeedit": func() {
			started()
			p, _ := config.Path()
			_ = os.WriteFile(p, []byte(`{"app":{"theme":"dark"}}`), 0o600)
			// no Send now: the config watch alone must bring the hand edit to the theme
			until(func() bool { return mygo.Theme.Source() == "dark" })
			say("theme after the hand edit: %s", mygo.Theme.Source())
			click("Quit")
		},
	}
	// Step 4: run the script beside Run, and Run.
	switch f := script[name]; {
	case f == nil:
		say("no case %q", name)
		os.Exit(3)
	case name == "lockbusy":
		f() // the test takes the lock before Run asks for it
	default:
		go f()
	}
	code := Run(os.Stderr)
	say("Run returned %d, sends %d", code, d.count())
	os.Exit(code)
}
