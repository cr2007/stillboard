package main

import (
	"bytes"
	"context"
	"errors"
	"log"
	"strings"
	"sync"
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
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	p, err := lock.InstancePath()
	if err != nil {
		t.Fatal(err)
	}
	release, err := lock.Try(p)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	var buf bytes.Buffer
	if got := run(nil, &buf); got != 1 {
		t.Fatalf("exit = %d, want 1", got)
	}
	if buf.String() != "stillboard is already running\n" {
		t.Fatalf("stderr = %q", buf.String())
	}
}

func TestUsage(t *testing.T) {
	if !strings.Contains(usage, "stillboard run") {
		t.Fatalf("usage = %q", usage)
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

// A body that never returns after the quit signal (a hung send) must end through exit(1) after the wait.
func TestServeGivesUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var buf syncBuf
	e := newExits()
	hang := make(chan struct{})
	t.Cleanup(func() { close(hang) })
	go serve(ctx, log.New(&buf, "", 0), 20*time.Millisecond, e.exit, func() error {
		<-hang // like the library Update, it ignores ctx
		return nil
	})
	time.Sleep(50 * time.Millisecond)
	if got := e.list(); len(got) != 0 {
		t.Fatalf("exit before the signal: %v", got)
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
	if got := buf.String(); got != "gave up the stop frame after 0.02 s\n" {
		t.Fatalf("log = %q", got)
	}
}

func TestServeStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var buf syncBuf
	e := newExits()
	if got := serve(ctx, log.New(&buf, "", 0), 20*time.Millisecond, e.exit, func() error { return nil }); got != 0 {
		t.Fatalf("serve = %d, want 0", got)
	}
	time.Sleep(100 * time.Millisecond)
	if got := e.list(); len(got) != 0 {
		t.Fatalf("exit after serve returned: %v", got)
	}
	if buf.String() != "" {
		t.Fatalf("log = %q", buf.String())
	}
}

func TestServeError(t *testing.T) {
	var buf syncBuf
	e := newExits()
	body := func() error { return errors.New("the display is not monochrome") }
	if got := serve(context.Background(), log.New(&buf, "", 0), time.Hour, e.exit, body); got != 1 {
		t.Fatalf("serve = %d, want 1", got)
	}
	if buf.String() != "the display is not monochrome\n" {
		t.Fatalf("log = %q", buf.String())
	}
}
