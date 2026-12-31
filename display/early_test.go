package display_test

import (
	"testing"
	"testing/synctest"
	"time"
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
