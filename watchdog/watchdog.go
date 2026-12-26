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
	"path/filepath"
	"strings"
	"time"

	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/lock"
)

// Wait is how long the child waits for the instance lock and for the send. After it the child gives up.
const Wait = 60 * time.Second

// sendEvery is the wait after a failed try of the stop frame: another program can have the display for some seconds.
const sendEvery = 5 * time.Second

// Guard is the parent side of the pipe. A nil Guard does nothing.
type Guard struct{ in io.WriteCloser }

// Start runs the child. logPath is the log file that the child appends to, or "" for stderr only.
// It returns nil, and logs, when the child does not start: the parent runs on with no guard.
func Start(logger *log.Logger, logPath string) *Guard {
	exe, err := childPath(os.Getenv("APPIMAGE"), os.Getenv("APPDIR"), os.Executable)
	if err != nil {
		logger.Printf("watchdog: %v", err)
		return nil
	}
	cmd := childCmd(exe, logPath)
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

// childCmd gives the command of the child, in its own session.
func childCmd(exe, logPath string) *exec.Cmd {
	cmd := exec.Command(exe, "watchdog", "-log", logPath) // "" parses to no log file
	cmd.Stderr = os.Stderr
	detach(cmd)
	return cmd
}

// childPath gives the program of the child: appImage (the APPIMAGE variable) when exe is in appDir (APPDIR, the
// mount of that image), else exe. In an AppImage, exe is in the mount, which can end when the parent dies. Another
// AppImage passes its own APPIMAGE to its child processes, so a deb or tar.gz stillboard must not run it.
func childPath(appImage, appDir string, exe func() (string, error)) (string, error) {
	p, err := exe()
	if err != nil {
		return "", err
	}
	if appImage != "" && appDir != "" && strings.HasPrefix(p, filepath.Clean(appDir)+string(filepath.Separator)) {
		return appImage, nil
	}
	return p, nil
}

// Done tells the child that the quit was clean. Call it when the stop frame went out, or when the loop tried for its full
// time. With no Done, the end of the parent starts the child: a crash, or a quit that hangs.
func (g *Guard) Done() {
	if g != nil {
		_, _ = g.in.Write([]byte("ok"))
		_ = g.in.Close()
	}
}

// Deps are the lock, the send, the clock and the times that [Watch] uses. Tests replace them.
type Deps struct {
	Lock    func() (release func(), err error) // the instance lock, with no wait
	Send    func(at time.Time) error           // the stop frame with the time at
	Log     *log.Logger
	Now     func() time.Time
	OnCrash func()        // called once when in ends with no ok
	Poll    time.Duration // the gap between lock tries
	Wait    time.Duration // the longest wait for the lock and the sends
}

// Watch reads in until it ends and returns the exit code. It sends the stop frame only when in ends with no "ok".
func Watch(in io.Reader, d Deps) int {
	// Step 1: wait for the end of in. "ok" is a clean quit.
	b, _ := io.ReadAll(io.LimitReader(in, 16))
	if string(b) == "ok" {
		return 0
	}
	at := d.Now()
	d.OnCrash()
	// Step 2: wait for the instance lock until Wait ends.
	end := time.Now().Add(d.Wait)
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
		if time.Now().After(end) {
			d.Log.Print("watchdog: the instance lock stayed busy; no stop frame")
			return 1
		}
		time.Sleep(d.Poll)
	}
	// Step 3: send the stop frame, with new tries until Wait ends.
	err := d.Send(at)
	for ; err != nil && !errors.Is(err, display.ErrAsleep) && time.Until(end) > sendEvery; err = d.Send(at) {
		time.Sleep(sendEvery)
	}
	if err == nil {
		d.Log.Printf("stillboard crashed; the watchdog sent the stop frame for %s", at.Format("15:04"))
		return 0
	}
	d.Log.Printf("stillboard crashed; the watchdog could not send the stop frame for %s: %v", at.Format("15:04"), err)
	return 1
}
