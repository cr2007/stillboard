package display_test

import (
	"context"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/loop"
)

// earlyBench runs script on the loop and the link on the fake radio of the stress test, with a connect of 4.8 s and one
// agent that is done. at waits until a time since the start and until the loop blocks.
func earlyBench(t *testing.T, script func(t *testing.T, b *bench, at func(time.Duration), stop func() error)) {
	t.Helper()
	noKeys(t)
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		b, out, stop := launch(t, stressCase{rows: []row{{connect: 4800 * time.Millisecond}}, within: time.Minute}, 1)
		script(t, b, func(d time.Duration) {
			time.Sleep(time.Until(start.Add(d)))
			synctest.Wait()
		}, stop)
		b.mu.Lock()
		b.stopping = true
		b.mu.Unlock()
		_ = stop()
		if strings.Contains(out.String(), context.Canceled.Error()) {
			t.Error("the log shows the quit as a failure")
		}
		if t.Failed() {
			t.Logf("log:\n%s", out)
		}
	})
}

// The person answers in the hold. The early link for the overlay stays open past the hold, and the frame of the answer
// must still find an open link at the end of its pause.
func TestEarlyLinkAfterAnswer(t *testing.T) {
	earlyBench(t, func(t *testing.T, b *bench, at func(time.Duration), _ func() error) {
		at(2 * time.Minute)
		b.need(17 * time.Second)
		b.mu.Lock()
		asked := b.good
		b.mu.Unlock()
		at(3 * time.Minute)
		b.mu.Lock()
		defer b.mu.Unlock()
		if wait := b.good.data.Sub(asked.picture); b.good == asked || wait != pause {
			t.Errorf("the data of the answer starts %v after the picture of the question, want %v", wait, pause)
		}
	})
}

// The display restarts while a change waits. The early connect clears its reboot flag, and then the change goes back: a
// frame must still replace the start screen.
func TestRestartBeforeEarlyConnect(t *testing.T) {
	earlyBench(t, func(t *testing.T, b *bench, at func(time.Duration), _ func() error) {
		at(20 * time.Second) // the first picture came at 15 s
		b.mu.Lock()
		old := slices.Clone(b.list)
		b.mu.Unlock()
		b.change(false, nil)
		at(28 * time.Second)
		b.mu.Lock()
		b.restart()
		b.mu.Unlock()
		at(44 * time.Second)
		b.mu.Lock()
		if b.rebooted || b.link == nil {
			t.Error("no early link is open")
		}
		b.list, b.versions = old, append(b.versions, version{time.Now(), old, false})
		b.mu.Unlock()
		b.trig <- struct{}{}
		at(time.Hour)
		b.mu.Lock()
		defer b.mu.Unlock()
		if b.glass == nil {
			t.Error("the start screen is still on the display after 1 h")
		}
	})
}

// The display is gone and the person quits just after an early connect started. The connect must end then: a hang of
// 20 s and the tries of the stop frame together take longer than the app waits.
func TestQuitInEarlyConnect(t *testing.T) {
	earlyBench(t, func(t *testing.T, b *bench, at func(time.Duration), stop func() error) {
		at(20 * time.Second) // the first picture came at 15 s
		b.change(false, nil)
		at(34500 * time.Millisecond) // the early connect starts at 35 s
		b.mu.Lock()
		b.goneFrom, b.goneTo = time.Now(), time.Now().Add(time.Hour)
		b.mu.Unlock()
		at(35500 * time.Millisecond)
		b.mu.Lock()
		if b.link == nil || b.link.up {
			t.Error("no early connect runs")
		}
		b.stopping = true
		b.mu.Unlock()
		quit := time.Now()
		if err := stop(); err == nil {
			t.Error("the stop frame went to a display that is gone")
		}
		if took := time.Since(quit); took >= loop.StopWait {
			t.Errorf("the quit took %v, want less than %v", took, loop.StopWait)
		}
	})
}
