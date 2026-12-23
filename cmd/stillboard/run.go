package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/lock"
	"github.com/cr2007/stillboard/loop"
	"github.com/cr2007/stillboard/watchdog"
)

// quitSignals end run with the stop frame. SIGHUP comes when the terminal or the tuios pane closes.
var quitSignals = []os.Signal{os.Interrupt, syscall.SIGTERM, syscall.SIGHUP}

// signals gives quitSignals, without SIGHUP when nohup set it to ignored.
func signals() []os.Signal {
	if signal.Ignored(syscall.SIGHUP) {
		return quitSignals[:2]
	}
	return quitSignals
}

// run shows the agent board on the display until a quit signal and returns the exit code.
func run(args []string, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "run: unexpected argument", args[0])
		return 2
	}
	// Step 1: take the instance lock and find the config.
	path, err := lock.InstancePath()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	release, err := lock.Try(path)
	if errors.Is(err, lock.ErrBusy) {
		fmt.Fprintln(stderr, "stillboard is already running")
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer release()
	cfgPath, err := config.Path()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}

	// Step 2: run the loop until a quit signal, with the watchdog.
	ctx, stop := signal.NotifyContext(context.Background(), signals()...)
	defer stop()
	logger := log.New(stderr, "", log.LstdFlags) // the battery line gets its time from these flags
	sock := agents.SocketPath()
	list := func(ctx context.Context) ([]agents.Agent, error) { return agents.List(ctx, sock) }
	focus := func(ctx context.Context, a agents.Agent) error { return agents.Focus(ctx, sock, a) }
	d := display.NewLink(filepath.Dir(path), devicelock.Path()) // the instance lock is in the cache folder
	guard := watchdog.Start(logger, "")                         // run keeps stderr
	code := serve(ctx, stop, logger, loop.StopWait, os.Exit, func() error {
		return loop.Run(ctx, &config.File{Path: cfgPath}, list, focus, agents.Triggers(ctx, sock, logger.Printf), d, logger, nil)
	})
	guard.Done() // after the stop frame; an exit(1) of serve on a hung send gives no ok
	return code
}

// serve runs body and gives the exit code. When ctx ends, serve calls stop, so that a second Ctrl-C or SIGTERM
// quits at once; SIGHUP stays caught. When body has not returned wait after ctx ends, serve logs and calls exit(1):
// the library Update ignores ctx, so only this ends a send that was in progress at the signal.
func serve(ctx context.Context, stop func(), log *log.Logger, wait time.Duration, exit func(int), body func() error) int {
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE) // a closed stderr (tee ended) must not kill run before the stop frame
	done := make(chan struct{})
	defer close(done)
	unhook := context.AfterFunc(ctx, func() {
		signal.Ignore(syscall.SIGHUP) // a terminal close sends SIGHUP twice; only Ctrl-C or SIGTERM quits at once
		stop()
		log.Print("stopping: the stop frame goes to the display; press Ctrl-C again to quit now")
		t := time.NewTimer(wait)
		defer t.Stop()
		select {
		case <-done:
		case <-t.C:
			log.Printf("gave up the stop frame after %g s", wait.Seconds())
			exit(1)
		}
	})
	defer unhook() // before close(done) and before the stop of run: an end with no signal logs nothing
	if err := body(); err != nil {
		log.Print(err)
		return 1
	}
	return 0
}
