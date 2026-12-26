package app

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/lock"
	"github.com/cr2007/stillboard/loop"
	"github.com/cr2007/stillboard/watchdog"
	"github.com/egoist/mygo"
)

//go:embed tray.png
var trayIcon []byte

// newDisplay makes the display link of dir and the device lock path. A test of [Run] replaces it.
var newDisplay = func(dir, lockPath string) loop.Display { return display.NewLink(dir, lockPath) }

// stopWait is how long a quit waits for the stop frame. A test of [Run] shortens it.
var stopWait = loop.StopWait

// lockWait is how long a start waits for a busy instance lock: after a crash the watchdog holds it while it sends.
var lockWait = watchdog.Wait

// runService is the service of the running app, for a test of [Run].
var runService *Service

// Run runs the app until it quits and returns the exit code: the loop in a goroutine, one window and a tray icon.
// A second start shows the window of the first. stderr gets the errors before the log file opens, and the log.
func Run(stderr io.Writer) int {
	// Step 1: take the single-instance lock and find the paths.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) // a closed stderr must not kill the app: the board would stop
	if runtime.GOOS == "linux" {
		runtimeDir("/run/user/" + strconv.Itoa(os.Getuid()))
	}
	if !mygo.App.RequestSingleInstanceLock() {
		return 0 // the running app shows its window
	}
	cfgPath, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	path, err := lock.InstancePath()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	// Step 2: make the display link and the service that the window calls.
	d := newDisplay(filepath.Dir(path), devicelock.Path()) // the instance lock is in the cache folder
	sock := agents.SocketPath()
	list := func(ctx context.Context) ([]agents.Agent, error) { return agents.List(ctx, sock) }
	s := newService(cfgPath, list, d.Size())
	runService = s
	mygo.Bind(s)
	mygo.Theme.SetSource(themeSource(s.Config().App.Theme)) // before the window shows

	// Step 3: hook the app events. The main thread only reads and writes these.
	var (
		win     *mygo.Window
		running bool               // the loop runs: a quit waits for its stop frame
		ctx     context.Context    // the loop context
		stop    context.CancelFunc // ends the loop
		again   bool               // a second start came while the loop stopped: the app starts again after it
		gaveUp  bool               // the stop frame did not end in time: the watchdog must send it
		watched sync.WaitGroup     // the watch of config.json; Run waits for it
		release func()             // the instance lock; held until Run returns
		guard   *watchdog.Guard    // the crash watchdog
		logFile string             // the log file path, or "" before it opens
		logger  = log.New(stderr, "", log.LstdFlags)
	)
	show := func() {
		if win != nil {
			win.Show()
			win.Focus()
		}
	}
	mygo.App.OnSecondInstance(func([]string, string) {
		show()
		if ctx != nil && ctx.Err() != nil {
			again = true
		}
	})
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			show()
		}
	})
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if !running {
			return
		}
		if !e.SessionEnding {
			e.PreventDefault() // the app quits when the loop has sent the stop frame
		}
		stop()
		// the library Update ignores ctx: only this ends a send that runs at the quit
		time.AfterFunc(stopWait, func() {
			logger.Printf("gave up the stop frame after %g s", stopWait.Seconds())
			mygo.RunOnMain(func() {
				if again { // the app quits and starts again; the watchdog sends the stop frame
					gaveUp, running = true, false
					mygo.App.Relaunch()
					return
				}
				mygo.App.Exit(1)
			})
		})
	})
	if !signal.Ignored(syscall.SIGHUP) { // nohup: the person wants the app to live on
		quitOnHangup(mygo.App.Quit)
	}

	// Step 4: when the app is ready, start the loop, the window and the tray.
	mygo.App.WhenReady(func() {
		// Step 4.1: open the log file and check the sandbox.
		if dir, err := mygo.App.Path(mygo.PathLogs); err == nil {
			if f, err := watchdog.OpenLog(filepath.Join(dir, "stillboard.log")); err == nil {
				logFile = filepath.Join(dir, "stillboard.log")
				logger.SetOutput(io.MultiWriter(f, stderr)) // the file first: a GUI app on Windows has no stderr
			}
		}
		refuse := func(msg string) { // a start from the desktop menu has no terminal: the person reads the dialog
			logger.Print(msg)
			go func() { // the dialog waits for the main thread
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError, Message: msg})
				mygo.App.Exit(1)
			}()
		}
		if msg := sandboxProblem(); msg != "" { // before the window: WebKitGTK aborts with a core dump
			refuse(msg)
			return
		}
		// Step 4.2: take the instance lock and start the loop.
		var err error
		release, err = tryLock(path, logger) // here, not before Run: mygo generate runs main up to Run
		if errors.Is(err, lock.ErrBusy) {
			err = errors.New("stillboard is already running")
		}
		if err != nil {
			refuse(err.Error())
			return
		}

		guard = watchdog.Start(logger, logFile) // the child logs its crash line to the same file
		ctx, stop = context.WithCancel(context.Background())
		running = true
		watched.Go(func() { s.watch(ctx) })
		lost := mygo.NewNotification(mygo.NotificationOptions{ID: "display-lost", Title: "The display does not answer",
			Body: fmt.Sprintf("stillboard has not reached it for %d minutes. Make sure that it is on, charged and near this computer.",
				lostAfter/time.Minute)})
		s.lost = &lostAlarm{close: lost.Close, show: func() { // set before the loop starts: update reads it
			if err := lost.Show(); err != nil {
				logger.Printf("notification: %v", err)
			}
		}}
		hook := &loop.Hook{Status: s.update, Commands: s.cmds}
		go func() {
			focus := func(ctx context.Context, a agents.Agent) error { return agents.Focus(ctx, sock, a) }
			err := loop.Run(ctx, &config.File{Path: cfgPath}, list, focus, agents.Triggers(ctx, sock, logger.Printf), d, logger, hook)
			if err != nil {
				logger.Print(err)
				s.fail(err)
			}
			mygo.RunOnMain(func() {
				running = false
				if ctx.Err() != nil { // a quit waits for this
					guard.Done() // the stop frame tries ended, good or not: MyGo can end the process before Run returns
					if again {
						mygo.App.Relaunch()
					} else {
						mygo.App.Quit()
					}
				}
			})
		}()

		// Step 4.3: open the window, keep it on its page, and add the tray icon.
		win = mygo.NewWindow(mygo.WindowOptions{Title: "stillboard", URL: "/", Width: 1440, Height: 900,
			Hidden:          mygo.App.WasOpenedAtLogin(),
			BackgroundColor: "light-dark(#ebe9e4, #181b1e)"}) // the page ground: no white flash on a dark desktop
		origin := appOrigin(mygo.IsDev(), os.Getenv("MYGO_DEV_URL"))
		win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) { // a link to elsewhere must not get the bindings
			if !sameOrigin(e.URL, origin) {
				e.PreventDefault()
			}
		})
		win.Page().OnRenderProcessGone(func(reason string) { // else the window stays empty until a restart
			logger.Printf("the window page ended (%s): loading it again", reason)
			win.Page().Reload()
		})
		win.Page().SetWindowOpenHandler(func(mygo.WindowOpenRequest) *mygo.WindowOptions { return nil })
		win.OnClose(func(e *mygo.CloseEvent) {
			if running { // a close keeps the app in the tray
				e.PreventDefault()
				win.Hide()
			}
		})
		if _, err := mygo.NewTray(mygo.TrayOptions{Icon: trayIcon, IconIsTemplate: true, ToolTip: "stillboard",
			Menu: mygo.NewMenu([]*mygo.MenuItem{
				{Label: "stillboard", Disabled: true}, // GNOME shows no tooltip: the menu names the app
				mygo.Separator(),
				{Label: "Show window", Click: func(*mygo.MenuItem, *mygo.Window) { show() }},
				{Label: "Send now", Click: func(*mygo.MenuItem, *mygo.Window) { _ = s.SendNow() }},
				{Label: "Previous view", Click: func(*mygo.MenuItem, *mygo.Window) { _ = s.PrevView() }},
				{Label: "Next view", Click: func(*mygo.MenuItem, *mygo.Window) { _ = s.NextView() }},
				mygo.Separator(),
				{Label: "Quit", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
			})}); err != nil {
			logger.Printf("tray: %v", err)
		}
	})
	// Step 5: make the folders private, run the app until it quits, then stop the config watch and the watchdog.
	if logs, err := mygo.App.Path(mygo.PathLogs); err == nil {
		private(filepath.Dir(cfgPath), logs)
	}
	err = mygo.App.Run()
	if stop != nil { // nil when the start was refused. A quit after a dead loop has not called it: the watch runs on
		stop()
	}
	watched.Wait()
	if !gaveUp {
		guard.Done()
	}
	if release != nil {
		release()
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

// tryLock takes the instance lock. While the watchdog of a crash holds it, it waits up to [lockWait]. Another holder
// gives [lock.ErrBusy] after a second look: the watchdog writes its name just after it takes the lock.
func tryLock(path string, logger *log.Logger) (func(), error) {
	end := time.Now().Add(lockWait)
	for try := 0; ; try++ {
		release, err := lock.Try(path)
		watchdog := lock.Holder(path) == "watchdog"
		if !errors.Is(err, lock.ErrBusy) || time.Now().After(end) || try > 0 && !watchdog {
			return release, err
		}
		if try == 1 {
			logger.Printf("the crash watchdog has the instance lock: waiting up to %g s for it", lockWait.Seconds())
		}
		time.Sleep(250 * time.Millisecond)
	}
}

// appOrigin is the origin the window loads "/" from: MyGo's dev server in `mygo dev`, else its frontend scheme.
// WebView2 serves mygo://localhost as http://mygo.localhost, but MyGo gives handlers the mygo:// URL on every OS.
func appOrigin(dev bool, devURL string) string {
	if dev && devURL != "" {
		if u, err := url.Parse(devURL); err == nil && u.Host != "" {
			return strings.ToLower(u.Scheme + "://" + u.Host)
		}
	}
	return "mygo://localhost"
}

// sameOrigin reports whether raw is a URL at origin ("scheme://host[:port]"), with any path, query or hash.
func sameOrigin(raw, origin string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" {
		return false
	}
	return strings.ToLower(u.Scheme+"://"+u.Host) == origin
}

// quitOnHangup calls quit at the first SIGHUP, then ignores SIGHUP: a terminal close sends it twice.
// MyGo catches only SIGINT and SIGTERM.
func quitOnHangup(quit func()) {
	c := make(chan os.Signal, 1)
	signal.Notify(c, syscall.SIGHUP)
	go func() {
		<-c
		signal.Ignore(syscall.SIGHUP)
		quit()
	}()
}

// private makes the config and log folders 0700 and the MyGo crash log 0600. MyGo makes them 0755 and 0644, so other
// accounts could list the files and read a crash. Windows has no such modes.
func private(cfgDir, logs string) {
	if runtime.GOOS == "windows" {
		return
	}
	for _, d := range []string{cfgDir, logs} {
		_ = os.MkdirAll(d, 0o700)
		_ = os.Chmod(d, 0o700)
	}
	crash := filepath.Join(logs, "crash.log") // MyGo opens it in App.Run and keeps the mode of a file that exists
	if f, err := os.OpenFile(crash, os.O_CREATE|os.O_WRONLY, 0o600); err == nil {
		f.Close()
	}
	_ = os.Chmod(crash, 0o600)
}

// runtimeDir sets XDG_RUNTIME_DIR to dir when the session did not set it and dir is a private folder. MyGo keeps its
// single-instance socket in XDG_RUNTIME_DIR, else in the shared temp folder, where another account can make the
// socket first: each start then hands over to it and quits. The tuios client and the device lock use dir too.
func runtimeDir(dir string) {
	if os.Getenv("XDG_RUNTIME_DIR") != "" {
		return
	}
	if fi, err := os.Stat(dir); err == nil && fi.IsDir() && fi.Mode().Perm() == 0o700 {
		_ = os.Setenv("XDG_RUNTIME_DIR", dir)
	}
}
