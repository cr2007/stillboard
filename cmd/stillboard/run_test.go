package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/cr2007/stillboard/lock"
)

func TestRunExtraArg(t *testing.T) {
	var buf bytes.Buffer
	if got := run([]string{"x"}, &buf); got != 2 {
		t.Fatalf("exit = %d, want 2", got)
	}
	if !strings.Contains(buf.String(), "run: unexpected argument x") {
		t.Fatalf("stderr = %q", buf.String())
	}
}

func TestRunSecondInstance(t *testing.T) {
	// run must stop at the lock: if it does not, it finds no tuios and no device lock of the person.
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	t.Setenv("XDG_RUNTIME_DIR", t.TempDir())
	t.Setenv("TUIOS_SOCKET", filepath.Join(t.TempDir(), "none", "none.sock")) // a missing folder: no daemon
	p, err := lock.InstancePath()
	if err != nil {
		t.Fatal(err)
	}
	release, err := lock.Try(p)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := lock.Try(p); !errors.Is(err, lock.ErrBusy) {
		t.Fatalf("a second lock.Try gives %v, want ErrBusy; run would start", err)
	}
	var buf bytes.Buffer
	if got := run(nil, &buf); got != 1 {
		t.Fatalf("exit = %d, want 1", got)
	}
	if buf.String() != "stillboard is already running\n" {
		t.Fatalf("stderr = %q", buf.String())
	}
}

// exits records the codes given to a fake os.Exit.
type exits struct {
	mu    sync.Mutex
	codes []int
	got   chan struct{}
}

func newExits() *exits { return &exits{got: make(chan struct{}, 1)} }

func (e *exits) exit(code int) {
	e.mu.Lock()
	e.codes = append(e.codes, code)
	e.mu.Unlock()
	e.got <- struct{}{}
}

func (e *exits) list() []int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]int(nil), e.codes...)
}

// syncBuf is a bytes.Buffer that the watchdog goroutine and the test can share.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// serveChild is the child side of a signal test: it runs serve with the real quit signals and exits. Its stop frame
// lasts until stdin ends: the parent closes it after its last signal. [startChild] starts it.
func serveChild() {
	ctx, stop := signal.NotifyContext(context.Background(), quitSignals...)
	defer stop()
	os.Stdout.WriteString("ready\n") // the parent sends the signals only now
	os.Exit(serve(ctx, stop, log.New(os.Stderr, "", 0), 10*time.Second, os.Exit, func() error {
		<-ctx.Done()
		_, _ = io.Copy(io.Discard, os.Stdin) // the stop frame
		os.Stdout.WriteString("stop frame sent\n")
		return nil
	}))
}

// startChild runs the test binary again with only the test name and with env set to 1, and waits for the ready line
// of [serveChild]. Close in to end the stop frame of the child. A fixed sleep is not enough on a slow runner: a SIGHUP that comes before the child calls Notify is
// lost where the parent ignores SIGHUP (the CI runners do), and the child then waits for ever.
func startChild(t *testing.T, name, env string) (cmd *exec.Cmd, out *syncBuf, in io.Closer) {
	t.Helper()
	cmd = exec.Command(os.Args[0], "-test.run=^"+name+"$")
	cmd.Env = append(os.Environ(), env+"=1")
	out = &syncBuf{}
	cmd.Stdout, cmd.Stderr = out, out
	in, err := cmd.StdinPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	waitOutput(t, cmd, out, "ready")
	return cmd, out, in
}

// waitOutput waits up to 30 s until out holds text. Else it kills cmd and fails t.
func waitOutput(t *testing.T, cmd *exec.Cmd, out *syncBuf, text string) {
	t.Helper()
	for deadline := time.Now().Add(30 * time.Second); !strings.Contains(out.String(), text); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			t.Fatalf("no %q from the child after 30 s; output %q", text, out.String())
		}
	}
}

// waitExit waits up to 30 s for the end of cmd and gives its error. Else it kills cmd and fails t.
func waitExit(t *testing.T, cmd *exec.Cmd, out *syncBuf) error {
	t.Helper()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		return err
	case <-time.After(30 * time.Second):
		_ = cmd.Process.Kill()
		t.Fatalf("the child did not end within 30 s; output %q", out.String())
		return nil
	}
}

const stopping = "stopping: the stop frame goes to the display; press Ctrl-C again to quit now\n"

// A body that never returns after the quit signal (a hung send) must end through exit(1) after the wait.
// The first signal also calls stop, so that a second signal quits at once.
func TestServeGivesUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var buf syncBuf
	var stops atomic.Int32
	e := newExits()
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	go serve(ctx, func() { stops.Add(1) }, log.New(&buf, "", 0), 20*time.Millisecond, e.exit, func() error {
		<-hang // like the library Update, it ignores ctx
		return nil
	})
	time.Sleep(50 * time.Millisecond)
	if got := e.list(); len(got) != 0 || stops.Load() != 0 {
		t.Fatalf("before the signal: exit %v, stop calls %d", got, stops.Load())
	}
	cancel()
	select {
	case <-e.got:
	case <-time.After(5 * time.Second):
		t.Fatal("no exit 5 s after the signal")
	}
	if got := e.list(); len(got) != 1 || got[0] != 1 {
		t.Fatalf("exit codes = %v, want [1]", got)
	}
	if got := buf.String(); got != stopping+"gave up the stop frame after 0.02 s\n" {
		t.Fatalf("log = %q", got)
	}
	if n := stops.Load(); n != 1 {
		t.Fatalf("stop calls = %d, want 1", n)
	}
}

func TestServeStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var buf syncBuf
	var stops atomic.Int32
	e := newExits()
	time.AfterFunc(10*time.Millisecond, cancel)
	body := func() error { <-ctx.Done(); time.Sleep(5 * time.Millisecond); return nil } // like loop.Run while the stop frame goes out
	// 200 ms leaves room for a busy runner: Windows sleeps in steps of about 15.6 ms. A timer that fires after serve
	// returned still shows within the 400 ms wait below.
	if got := serve(ctx, func() { stops.Add(1) }, log.New(&buf, "", 0), 200*time.Millisecond, e.exit, body); got != 0 {
		t.Fatalf("serve = %d, want 0", got)
	}
	time.Sleep(400 * time.Millisecond)
	if got := e.list(); len(got) != 0 {
		t.Fatalf("exit after serve returned: %v", got)
	}
	if got := buf.String(); got != stopping {
		t.Fatalf("log = %q", got)
	}
	if n := stops.Load(); n != 1 {
		t.Fatalf("stop calls = %d, want 1", n)
	}
}

// An end with no signal logs only the error, also when run cancels ctx after serve returns.
func TestServeError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var buf syncBuf
	var stops atomic.Int32
	e := newExits()
	body := func() error { return errors.New("the display is not monochrome") }
	if got := serve(ctx, func() { stops.Add(1) }, log.New(&buf, "", 0), 20*time.Millisecond, e.exit, body); got != 1 {
		t.Fatalf("serve = %d, want 1", got)
	}
	cancel() // the deferred stop of run
	time.Sleep(100 * time.Millisecond)
	if got := buf.String(); got != "the display is not monochrome\n" {
		t.Fatalf("log = %q", got)
	}
	if got := e.list(); len(got) != 0 || stops.Load() != 0 {
		t.Fatalf("exit %v, stop calls %d, want none", got, stops.Load())
	}
}

// Closing the terminal or the tuios pane sends SIGHUP: run must quit with the stop frame, not die.
func TestQuitOnHangup(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no SIGHUP on Windows")
	}
	guard := make(chan os.Signal, 1) // without SIGHUP in quitSignals, the hangup must not kill the test
	signal.Notify(guard, syscall.SIGHUP)
	defer signal.Stop(guard)
	ctx, stop := signal.NotifyContext(context.Background(), quitSignals...)
	defer stop()
	p, err := os.FindProcess(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Signal(syscall.SIGHUP); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("SIGHUP does not end the run context")
	}
}

// A terminal close with a shell in the pane gives two SIGHUPs: the shell sends one to its jobs, and the kernel
// sends one to the old foreground group when the shell exits. The stop frame must still go out.
func TestServeTwoHangups(t *testing.T) {
	if os.Getenv("STILLBOARD_HUP_CHILD") == "1" {
		serveChild()
	}
	if runtime.GOOS == "windows" {
		t.Skip("no SIGHUP on Windows")
	}
	cmd, out, in := startChild(t, "TestServeTwoHangups", "STILLBOARD_HUP_CHILD")
	for range 2 {
		if err := cmd.Process.Signal(syscall.SIGHUP); err != nil {
			t.Fatal(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	in.Close()
	if err := waitExit(t, cmd, out); err != nil || !strings.Contains(out.String(), "stop frame sent") {
		t.Fatalf("exit %v, output %q; want exit 0 and the stop frame", err, out.String())
	}
}
