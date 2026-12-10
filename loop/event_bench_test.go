package loop

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
)

// BenchmarkEventNoChange is the cost of one tuios event that changes nothing on the panel, the most common event: the
// real Run loop with the render fixture's agents, a fake display and a fake tuios. The trigger channel has no buffer,
// so a send ends only when the loop waits again: each op is one whole pass.
func BenchmarkEventNoChange(b *testing.B) {
	raw, err := os.ReadFile("../board/testdata/agents.json")
	if err != nil {
		b.Fatal(err)
	}
	var f struct {
		Agents []agents.Agent `json:"agents"`
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		b.Fatal(err)
	}
	d := &fakeDisplay{t0: time.Now(), size: display.DefaultSize}
	tu := &fakeTuios{list: f.Agents}
	trig := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, &config.File{Path: filepath.Join(b.TempDir(), "config.json")}, tu.List, nil, trig, d, log.New(io.Discard, "", 0), nil)
	}()
	defer func() { cancel(); <-done }()
	trig <- struct{}{} // waits until the first pass has sent the board
	b.ReportAllocs()
	for b.Loop() {
		trig <- struct{}{}
	}
	b.StopTimer()
	if n := len(d.sends); n > 3 {
		b.Fatalf("%d sends: the events changed the board", n)
	}
}
