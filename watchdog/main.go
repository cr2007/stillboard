package watchdog

import (
	"context"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/lock"
	"github.com/cr2007/stillboard/loop"
)

// Main is the hidden command "stillboard watchdog": it runs [Watch] on stdin. It returns the exit code.
func Main(args []string) int {
	// A terminal close or Ctrl-C goes to the process group of the terminal: the parent quits alone.
	signal.Ignore(syscall.SIGHUP, os.Interrupt)
	// Step 1: read the arguments and open the log.
	logger := log.New(os.Stderr, "", log.LstdFlags)
	logPath, err := parseArgs(args)
	if err != nil {
		logger.Print("watchdog: ", err)
		return 2
	}
	if logPath != "" {
		if f, err := OpenLog(logPath); err == nil {
			defer f.Close()
			logger.SetOutput(io.MultiWriter(f, os.Stderr))
		}
	}
	// Step 2: find the instance lock and the config.
	path, err := lock.InstancePath()
	if err != nil {
		logger.Printf("watchdog: %v", err)
		return 1
	}
	cfgPath, err := config.Path()
	if err != nil {
		logger.Printf("watchdog: %v", err)
		return 1
	}
	// Step 3: watch stdin with the real lock and display.
	return Watch(os.Stdin, realDeps(logger, path, cfgPath))
}

// parseArgs reads the arguments after "watchdog" and gives the log file path, or "".
func parseArgs(args []string) (string, error) {
	fs := flag.NewFlagSet("watchdog", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	p := fs.String("log", "", "log file")
	err := fs.Parse(args)
	return *p, err
}

// exit ends the child. A test replaces it.
var exit = os.Exit

// realDeps gives the parts of the child: the instance lock at path, the config at cfgPath and the real display.
func realDeps(logger *log.Logger, path, cfgPath string) Deps {
	cfg := &config.File{Path: cfgPath}
	return Deps{
		Lock: func() (func(), error) { return lock.Try(path) },
		Send: func(at time.Time) error {
			c, err := cfg.Get() // a bad file gives the last good config and an error
			if err != nil {
				logger.Printf("watchdog: config: %v", err)
			}
			link := display.NewLink(filepath.Dir(path), devicelock.Path()) // takes the device lock in Send
			defer link.Close()
			return loop.SendStop(context.Background(), link, c, at, logger)
		},
		Log: logger, Now: time.Now,
		// the library send ignores its context: this timer ends a send that hangs
		OnCrash: func() { time.AfterFunc(Wait+5*time.Second, func() { logger.Print("watchdog: gave up"); exit(1) }) },
		Poll:    500 * time.Millisecond, Wait: Wait,
	}
}
