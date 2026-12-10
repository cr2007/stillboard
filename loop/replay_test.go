package loop

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/imaging"
	"github.com/cr2007/go-opendisplay/protocol"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
)

// A real trace holds pane names and folders: give it with -replay, never commit it. ("-trace" is the go test
// execution trace flag: it overwrites the file.)
var (
	traceFile   = flag.String("replay", "", "replay this agent trace (JSON lines) through Run and log the panel cost per hour")
	traceConfig = flag.String("replay-config", "", "the config.json for -replay; default: the built-in config")
	traceStart  = flag.Int64("replay-start", 0, "the Unix time in s at which Run starts, before the first line of -replay, "+
		"with its agents, as the live app did; default: the time of the first line")
)

// traceLine is one line of an agent trace: the tuios agent list from time T (Unix nanoseconds) on.
type traceLine struct {
	T      int64          `json:"t"`
	Agents []agents.Agent `json:"agents"`
}

// panelSend is one send to the panel model, at the trace time.
type panelSend struct {
	At      time.Time
	Refresh opendisplay.UpdateResult
	Bytes   int             // on the link, after encryption
	Region  image.Rectangle // the rectangle of a partial refresh
	Chirp   bool
	Changed int    // the pixels that differ from the last frame on the panel
	Cause   string // the change in the agent list since the last send, see [cause]
}

// The send time of the live panel (app25 to app29 logs, the first send of each run left out): the median of each
// refresh kind. The bytes do not change it in a fit (0.04 +- 0.08 s per kB).
const (
	fullSecs    = 11.8
	partialSecs = 10.0
)

// panelModel is a [Display] that shows each frame as [opendisplay.Device.Update] does on the live panel, with
// partial refresh support, and counts the bytes that the encrypted pipe write puts on the link.
type panelModel struct {
	*fakeDisplay
	state  imaging.PartialState
	shift  time.Duration // trace time minus bubble time
	list   func() []agents.Agent
	mu     sync.Mutex
	sends  []panelSend
	last   []agents.Agent // the list at the last send
	lastAt time.Time      // the bubble time of the last send
	closed bool           // record no more sends: the stop frame comes next
}

func (p *panelModel) Send(_ context.Context, f display.Frame, o display.SendOptions) (display.Sent, error) {
	// Step 1: choose the refresh as Device.Update does.
	s := panelSend{At: time.Now().Add(p.shift), Chirp: o.Chirp}
	if prev := p.state.Last(); prev != nil {
		s.Changed = int(display.Changed(prev, f.Idx)*float64(len(prev.Pix)) + 0.5)
	}
	if o.Full {
		p.state.Invalidate()
	}
	support, n := imaging.PartialRegions, p.state.Partials
	if o.FullAfter > 0 && n >= uint32(o.FullAfter) {
		support = imaging.PartialNone
	}
	r, res := imaging.ComputePartialRegion(f.Idx, &p.state, support, imaging.SchemeMono)
	switch res {
	case imaging.PartialNoChange:
		s.Refresh = opendisplay.Unchanged
	case imaging.PartialRegion:
		// Step 1.1: the old and new rectangle in one stream, compressed when that is shorter (sendPartial).
		oldSeg, _ := imaging.EncodeSegmentWire(p.state.Last(), r, imaging.SchemeMono)
		newSeg, _ := imaging.EncodeSegmentWire(f.Idx, r, imaging.SchemeMono)
		stream := append(oldSeg, newSeg...)
		s.Refresh, s.Region = opendisplay.UpdatedPartial, r
		s.Bytes = pipeBytes(min(len(imaging.Compress(stream)), len(stream)), true)
		p.state.Commit(1, f.Idx)
		p.state.Partials = n + 1
	default:
		s.Refresh, s.Bytes = opendisplay.UpdatedFull, pipeBytes(len(imaging.Compress(f.Data)), false)
		p.state.Commit(1, f.Idx)
	}
	// Step 2: record the send with its cause, then take the time of the live panel.
	p.mu.Lock()
	if !p.closed {
		list := p.list()
		s.Cause = cause(p.last, list, p.lastAt, time.Now(), len(p.sends) == 0)
		p.sends, p.last, p.lastAt = append(p.sends, s), list, time.Now()
	}
	p.mu.Unlock()
	secs := partialSecs
	if s.Refresh == opendisplay.UpdatedFull {
		secs = fullSecs
	}
	time.Sleep(time.Duration(secs * float64(time.Second)))
	return display.Sent{Refresh: s.Refresh, Bytes: s.Bytes}, nil
}

// pipeBytes gives the bytes of an encrypted pipe write of n data bytes on a link of the default frame size: the START
// (with the rectangle and old etag for a partial), the DATA frames and the END with an etag. Each frame is sealed. It
// counts no retransmit.
func pipeBytes(n int, partial bool) int {
	const seal = protocol.EnvelopeOverhead - 2 // the sealed frame keeps the 2-byte opcode
	chunk := protocol.DefaultMaxFrame - protocol.EnvelopeOverhead - 1
	var geo *protocol.PipePartial
	if partial {
		geo = &protocol.PipePartial{OldEtag: 1}
	}
	start, _ := protocol.PipeStart(true, 32, 8, protocol.DefaultMaxFrame, uint32(n), geo)
	etag := uint32(1)
	frames := (n + chunk - 1) / chunk
	return len(start) + seal + n + frames*(3+seal) + len(protocol.PipeEnd(protocol.RefreshFull, &etag)) + seal
}

// cause names the change from the agent list at the last send (at lastAt) to now (at t), the most visible first:
// "start"; "overlay" (a NEEDS YOU wait opens, closes, passes its hold or changes its message); "state" (a pane comes
// or goes, or its state word, name or folder changes); "subagents"; "state time" (the age restarts); or "time" (no
// change that the board shows: only time values moved, at a tick). The board shows the focus and the message of a
// pane only through the overlay.
func cause(last, now []agents.Agent, lastAt, t time.Time, first bool) string {
	if first {
		return "start"
	}
	waits := func(l []agents.Agent) []string {
		var w []string
		for _, a := range l {
			if a.State == "needs_input" && !a.Focused {
				w = append(w, a.Window)
			}
		}
		slices.Sort(w)
		return w
	}
	if !slices.Equal(waits(last), waits(now)) {
		return "overlay"
	}
	byWin := map[string]agents.Agent{}
	for _, a := range last {
		byWin[a.Window] = a
	}
	for _, a := range now {
		if a.State == "needs_input" && !a.Focused && a.Message != byWin[a.Window].Message {
			return "overlay"
		}
		if hold := time.Unix(0, a.StateAt).Add(agents.Hold); a.State == "needs_input" && !a.Focused && a.StateAt != 0 &&
			hold.After(lastAt) && !hold.After(t) {
			return "overlay"
		}
	}
	best := len(causes) - 1
	if len(last) != len(now) {
		best = 0
	}
	for _, a := range now {
		b, ok := byWin[a.Window]
		for i, changed := range []bool{
			!ok || a.State != b.State || a.FinishedUnread != b.FinishedUnread || a.BlockedBy != b.BlockedBy ||
				a.Name != b.Name || a.Cwd != b.Cwd || a.LimitResets != b.LimitResets,
			a.Subagents != b.Subagents || !slices.Equal(a.SubagentList, b.SubagentList),
			a.StateAt != b.StateAt,
		} {
			if changed {
				best = min(best, i)
				break
			}
		}
	}
	return causes[best]
}

// causes are the change kinds of [cause] after "overlay", the most visible first.
var causes = []string{"state", "subagents", "state time", "time"}

// readTrace reads a trace file, gzip compressed when its name ends in ".gz".
func readTrace(t testing.TB, path string) []traceLine {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(path, ".gz") {
		if r, err = gzip.NewReader(f); err != nil {
			t.Fatal(err)
		}
	}
	var lines []traceLine
	sc := bufio.NewScanner(r)
	sc.Buffer(nil, 16<<20)
	for sc.Scan() {
		var l traceLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			t.Fatalf("%s line %d: %v", path, len(lines)+1, err)
		}
		lines = append(lines, l)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if len(lines) == 0 {
		t.Fatalf("%s: no lines", path)
	}
	return lines
}

// pollSlack is the time from a whole minute after the first trace line within which a line is a tracerec poll.
const pollSlack = 250 * time.Millisecond

// replay runs [Run] from start (zero: the time of the first line) on the trace lines in a synctest bubble with the
// config cfg ("" for the built-in config) and gives the panel sends until 1 min after the last line. The bubble clock
// starts on the same weekday and local time as start, so the clock text has the same shape.
func replay(t *testing.T, lines []traceLine, cfg string, start time.Time) []panelSend {
	var sends []panelSend
	synctest.Test(t, func(t *testing.T) {
		// Step 1: move the bubble clock to the start, less whole weeks.
		const week = 7 * 24 * time.Hour
		first := time.Unix(0, lines[0].T)
		if !start.IsZero() && start.Before(first) {
			first = start
		}
		shift := first.Sub(time.Now()) / week * week
		time.Sleep(time.Until(first.Add(-shift)))
		at := func(l traceLine) time.Time { return time.Unix(0, l.T).Add(-shift) }
		moved := func(l traceLine) []agents.Agent {
			out := slices.Clone(l.Agents)
			for i := range out {
				if out[i].StateAt != 0 {
					out[i].StateAt -= int64(shift)
				}
				out[i].SubagentList = slices.Clone(out[i].SubagentList)
				for j := range out[i].SubagentList {
					if out[i].SubagentList[j].StartedAt != 0 {
						out[i].SubagentList[j].StartedAt -= int64(shift)
					}
				}
			}
			return out
		}
		// Step 2: start Run with the first list, the panel model and the config.
		tu := &fakeTuios{list: moved(lines[0])}
		d := &panelModel{fakeDisplay: &fakeDisplay{t0: time.Now(), size: display.DefaultSize}, shift: shift,
			list: func() []agents.Agent { l, _ := tu.List(context.Background()); return l }}
		f := &config.File{Path: filepath.Join(t.TempDir(), "config.json")}
		if cfg != "" {
			if err := os.WriteFile(f.Path, []byte(cfg), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		trig := make(chan struct{}, 1)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- Run(ctx, f, tu.List, nil, trig, d, log.New(io.Discard, "", 0), nil) }()
		// Step 3: give each line at its time with a trigger, as agents.Triggers does. tracerec also lists the agents
		// each minute from its first line: a change that it finds so came with no tuios event, so it gives no
		// trigger, and the loop sees it at its next pass.
		for _, l := range lines[1:] {
			time.Sleep(time.Until(at(l)))
			tu.edit(func([]agents.Agent) []agents.Agent { return moved(l) })
			if d := time.Duration(l.T-lines[0].T) % time.Minute; d > pollSlack && d < time.Minute-pollSlack {
				select {
				case trig <- struct{}{}:
				default:
				}
			}
		}
		time.Sleep(time.Until(at(lines[len(lines)-1]).Add(time.Minute)))
		synctest.Wait()
		d.mu.Lock()
		d.closed = true
		sends = d.sends
		d.mu.Unlock()
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	return sends
}

// costRow sums the sends of one hour or one cause.
type costRow struct {
	full, partial, unchanged, chirps, bytes int
	region                                  float64 // the sum of the partial region shares of the panel
}

func (c *costRow) add(s panelSend, w, h int) {
	switch s.Refresh {
	case opendisplay.UpdatedFull:
		c.full++
	case opendisplay.UpdatedPartial:
		c.partial++
		c.region += float64(s.Region.Dx()*s.Region.Dy()) / float64(w*h)
	default:
		c.unchanged++
	}
	if s.Chirp {
		c.chirps++
	}
	c.bytes += s.Bytes
}

func (c costRow) String() string {
	reg := 0.0
	if c.partial > 0 {
		reg = c.region / float64(c.partial) * 100
	}
	return fmt.Sprintf("%4d %7d %9d %5d %8d %6.0f%%", c.full+c.partial+c.unchanged, c.full, c.partial, c.chirps, c.bytes, reg)
}

// costTable gives the sends per hour and per cause as text.
func costTable(sends []panelSend) string {
	w, h := display.DefaultSize.Canvas()
	hours, byCause := map[string]*costRow{}, map[string]*costRow{}
	var all costRow
	for _, s := range sends {
		for _, k := range []struct {
			m   map[string]*costRow
			key string
		}{{hours, s.At.Format("2006-01-02 15h")}, {byCause, s.Cause}} {
			if k.m[k.key] == nil {
				k.m[k.key] = &costRow{}
			}
			k.m[k.key].add(s, w, h)
		}
		all.add(s, w, h)
	}
	var b strings.Builder
	head := "sends    full   partial chirps    bytes region\n"
	b.WriteString("hour           " + head)
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range hours {
			if !yield(k) {
				return
			}
		}
	}) {
		fmt.Fprintf(&b, "%-14s %s\n", k, hours[k])
	}
	fmt.Fprintf(&b, "%-14s %s\n\ncause          %s", "all", all, head)
	for _, k := range append([]string{"start", "overlay"}, causes...) {
		if byCause[k] != nil {
			fmt.Fprintf(&b, "%-14s %s\n", k, byCause[k])
		}
	}
	return b.String()
}

// TestReplayTrace replays the trace of -replay through Run and logs the panel cost per hour and per cause.
func TestReplayTrace(t *testing.T) {
	if *traceFile == "" {
		t.Skip("give a trace with -replay")
	}
	var cfg []byte
	if *traceConfig != "" {
		var err error
		if cfg, err = os.ReadFile(*traceConfig); err != nil {
			t.Fatal(err)
		}
	}
	var start time.Time
	if *traceStart != 0 {
		start = time.Unix(*traceStart, 0)
	}
	sends := replay(t, readTrace(t, *traceFile), string(cfg), start)
	t.Logf("\n%s", costTable(sends))
	for _, s := range sends {
		t.Logf("%s sent %s frame, %d bytes, %d px changed, region %v, cause %s", s.At.Format("15:04:05"), s.Refresh,
			s.Bytes, s.Changed, s.Region, s.Cause)
	}
}

// TestReplayDay replays a synthetic day (made-up panes in the shape of a recorded day: 30 min, state times that move
// only at the minute polls, the last 10 min with one long worker) through Run and checks the panel cost, so the replay
// harness keeps working. A wanted change of the board or the send rules changes this table: check the new table, then
// copy it here.
func TestReplayDay(t *testing.T) {
	local := time.Local
	time.Local = time.UTC // the clock text, and so the bytes, must not depend on the zone of the machine
	t.Cleanup(func() { time.Local = local })
	got := costTable(replay(t, readTrace(t, filepath.Join("testdata", "replay-day.jsonl.gz")), "", time.Time{}))
	const want = `
hour           sends    full   partial chirps    bytes region
2026-01-05 09h   30       8        22     3   269676     72%
all              30       8        22     3   269676     72%

cause          sends    full   partial chirps    bytes region
start             1       1         0     0     5728      0%
overlay           9       6         3     3    78406     90%
state            10       1         9     0   112531     86%
subagents         7       0         7     0    54733     58%
state time        2       0         2     0    16017     60%
time              1       0         1     0     2261     19%
`
	if got != want[1:] {
		t.Errorf("the panel cost changed; got\n%s\nwant\n%s", got, want[1:])
	}
}
