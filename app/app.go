package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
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
			p := filepath.Join(dir, "stillboard.log")
			if f, err := watchdog.OpenLog(p); err == nil {
				logFile = p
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
		// Step 4.2: take the instance lock and start the crash watchdog and the config watch.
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
		// Step 4.3: open the window and add the tray icon, then start the loop: update reads s.tray.
		win = openWindow(logger, func() bool { return running })
		s.tray = addTray(s, show, logger)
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
		byWatchdog := lock.Holder(path) == "watchdog"
		otherHolder := try > 0 && !byWatchdog
		lastTry := !errors.Is(err, lock.ErrBusy) || time.Now().After(end) || otherHolder
		if lastTry {
			return release, err
		}
		if try == 1 {
			logger.Printf("the crash watchdog has the instance lock: waiting up to %g s for it", lockWait.Seconds())
		}
		time.Sleep(250 * time.Millisecond)
	}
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
