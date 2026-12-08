// Package watchdog shows the stop frame after a crash of stillboard.
//
// The parent starts "stillboard watchdog" as a child with a pipe on its stdin. On a clean quit the parent
// writes "ok" after the stop frame. When the pipe closes with no "ok", the parent crashed or was killed.
// The child then sends the stop frame. A kill of the whole cgroup or scope (for example systemd-oomd) also
// kills the child: this case is not covered.
package watchdog

import (
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"time"

	"github.com/cr2007/stillboard/lock"
)

// Wait is how long the child waits for the instance lock and for the send. After it the child gives up.
const Wait = 60 * time.Second

// Guard is the parent side of the pipe. A nil Guard does nothing.
type Guard struct{ in io.WriteCloser }

// Start runs the child. logPath is the log file that the child appends to, or "" for stderr only. It returns nil, and logs, when the child does not start: the parent runs on with no guard.
func Start(logger *log.Logger, logPath string) *Guard {
	exe, err := os.Executable()
	if err != nil {
		logger.Printf("watchdog: %v", err)
		return nil
	}
	cmd := exec.Command(exe, childArgs(logPath)...)
	cmd.Stderr = os.Stderr
	detach(cmd)
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		logger.Printf("watchdog: %v", err)
		return nil
	}
	go cmd.Wait() // no zombie when the child ends before the parent
	return &Guard{in}
}

// Done tells the child that the quit was clean. Call it after the stop frame went out or failed.
func (g *Guard) Done() {
	if g != nil {
		_, _ = g.in.Write([]byte("ok"))
		_ = g.in.Close()
	}
}

// Deps are the parts that tests replace.
type Deps struct {
	Lock    func() (release func(), err error) // the instance lock, with no wait
	Send    func(at time.Time)                 // the stop frame with the time at
	Log     *log.Logger
	Now     func() time.Time
	OnCrash func()        // called once when in ends with no ok
	Poll    time.Duration // the gap between lock tries
	Wait    time.Duration // the longest wait for the lock
}

// Watch reads in until it ends and returns the exit code. It sends the stop frame only when in ends with no "ok".
func Watch(in io.Reader, d Deps) int {
	b, _ := io.ReadAll(io.LimitReader(in, 16))
	if string(b) == "ok" {
		return 0
	}
	at := d.Now()
	if d.OnCrash != nil {
		d.OnCrash()
	}
	timeout := time.After(d.Wait)
	for {
		release, err := d.Lock()
		if err == nil {
			defer release()
			break
		}
		if !errors.Is(err, lock.ErrBusy) {
			d.Log.Printf("watchdog: %v", err)
			return 1
		}
		select {
		case <-timeout:
			d.Log.Print("watchdog: the instance lock stayed busy; no stop frame")
			return 1
		case <-time.After(d.Poll):
		}
	}
	d.Send(at)
	d.Log.Printf("stillboard crashed; the watchdog sent the stop frame for %s", at.Format("15:04"))
	return 0
}
