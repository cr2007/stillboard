package app

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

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

// Run runs the app until it quits and returns the exit code: the loop in a goroutine, one window and a tray icon.
// A second start shows the window of the first. stderr gets the errors before the log file opens, and the log.
func Run(stderr io.Writer) int {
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
	d := display.NewLink(filepath.Dir(path), lock.DevicePath()) // the instance lock is in the cache folder
	sock := agents.SocketPath()
	list := func(ctx context.Context) ([]agents.Agent, error) { return agents.List(ctx, sock) }
	s := newService(cfgPath, list, d.Size())
	mygo.Bind(s)
	mygo.Theme.SetSource(themeSource(s.Config().App.Theme)) // before the window shows

	// The main thread only reads and writes these.
	var (
		win     *mygo.Window
		running bool               // the loop runs: a quit waits for its stop frame
		ctx     context.Context    // the loop context
		stop    context.CancelFunc // ends the loop
		again   bool               // a second start came while the loop stopped: the app starts again after it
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
		time.AfterFunc(loop.StopWait, func() {
			logger.Printf("gave up the stop frame after %g s", loop.StopWait.Seconds())
			mygo.App.Exit(1)
		})
	})

	if !signal.Ignored(syscall.SIGHUP) { // nohup: the person wants the app to live on
		quitOnHangup(mygo.App.Quit)
	}
	mygo.App.WhenReady(func() {
		if dir, err := mygo.App.Path(mygo.PathLogs); err == nil {
			if f, err := openLog(filepath.Join(dir, "stillboard.log")); err == nil {
				logFile = filepath.Join(dir, "stillboard.log")
				logger.SetOutput(io.MultiWriter(f, stderr)) // the file first: a GUI app on Windows has no stderr
			}
		}
		if msg := sandboxProblem(); msg != "" { // before the window: WebKitGTK aborts with a core dump
			logger.Print(msg)
			go mygo.App.Exit(1)
			return
		}
		var err error
		release, err = lock.Try(path) // here, not before Run: mygo generate runs main up to Run
		if errors.Is(err, lock.ErrBusy) {
			err = errors.New("stillboard is already running")
		}
		if err != nil {
			logger.Print(err)
			go func() { // the dialog waits for the main thread
				_, _ = mygo.Dialog.Message(mygo.MessageOptions{Type: mygo.MessageError, Message: err.Error()})
				mygo.App.Exit(1)
			}()
			return
		}

		guard = watchdog.Start(logger, logFile) // the child logs its crash line to the same file
		ctx, stop = context.WithCancel(context.Background())
		running = true
		hook := &loop.Hook{Status: s.update, Commands: s.cmds}
		go func() {
			focus := func(ctx context.Context, a agents.Agent) error { return agents.Focus(ctx, sock, a) }
			err := loop.Run(ctx, &config.File{Path: cfgPath}, list, focus, agents.Triggers(ctx, sock), d, logger, hook)
			if err != nil {
				logger.Print(err)
				s.fail(err)
			}
			mygo.RunOnMain(func() {
				running = false
				if ctx.Err() != nil { // a quit waits for this
					if again {
						mygo.App.Relaunch()
					} else {
						mygo.App.Quit()
					}
				}
			})
		}()

		win = mygo.NewWindow(mygo.WindowOptions{Title: "stillboard", URL: "/", Width: 1440, Height: 900,
			Hidden:          mygo.App.WasOpenedAtLogin(),
			BackgroundColor: "light-dark(#ebe9e4, #181b1e)"}) // the page ground: no white flash on a dark desktop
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
	err = mygo.App.Run()
	guard.Done() // the loop sent the stop frame before Run returned
	if release != nil {
		release()
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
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

// openLog opens the log file to append. A file over 1 MB starts again, as the MyGo crash log does.
func openLog(path string) (*os.File, error) {
	// Truncate before the open: on Windows an O_APPEND handle has no write access, so f.Truncate fails there.
	if st, err := os.Stat(path); err == nil && st.Size() > 1<<20 {
		_ = os.Truncate(path, 0)
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}
