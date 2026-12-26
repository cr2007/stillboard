// Command buttontest is a manual test of the display buttons (docs/superpowers/specs/2026-12-08-stillboard-buttons.md).
// It takes the device lock, scans the adverts of the display, can hold a link at the same time, and prints
// each change of the button data with a time. It never prints the address or the name of the display.
// Run it by hand only, with stillboard stopped: it uses the display.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	opendisplay "github.com/cr2007/go-opendisplay"
	"github.com/cr2007/go-opendisplay/advert"
	"github.com/cr2007/go-opendisplay/devicelock"
	"github.com/cr2007/go-opendisplay/transport/ble"
)

// linkFor is the link time of one per-update cycle: about one send (connect 14 to 26 s, refresh 5 to 22 s).
const linkFor = 20 * time.Second

// main reads the flags and runs the test.
func main() {
	dur := flag.Duration("t", 2*time.Minute, "stop after `DURATION`")
	hold := flag.Bool("hold", false, "held-link case: scan 5 s, then hold a link for the rest of the run and scan on")
	cycle := flag.Duration("cycle", 0, "per-update case: scan for `DURATION`, open a link for 20 s, close it, again")
	poll := flag.Duration("msd", time.Second, "while a link is open, read the advert data over it every `DURATION` (0: never)")
	flag.Parse()
	if err := run(*dur, *hold, *cycle, *poll); err != nil {
		fmt.Fprintln(os.Stderr, "buttontest:", err)
		os.Exit(1)
	}
}

// run takes the device lock and runs the test for dur: a scan only, or a held link (hold), or a link each cycle.
// poll is the time between two link reads.
func run(dur time.Duration, hold bool, cycle, poll time.Duration) error {
	// Step 1: check the flags and take the device lock.
	if hold && cycle > 0 {
		return errors.New("give -hold or -cycle, not both")
	}
	if path := devicelock.Path(); path != "" {
		unlock, err := devicelock.Try(path)
		if errors.Is(err, devicelock.ErrBusy) {
			return errors.New("the display is in use by another program: quit stillboard first")
		}
		if err != nil {
			return err
		}
		defer unlock()
	}
	// Step 2: run the test until dur ends or Ctrl-C.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, dur)
	defer cancel()

	p := newPrinter(os.Stdout)
	p.note(fmt.Sprintf("start: %s, hold %t, cycle %s, link read every %s. Ctrl-C stops.", dur, hold, cycle, poll))
	go p.status(ctx, 10*time.Second)
	err := p.run(ctx, hold, cycle, poll)
	if ctx.Err() != nil {
		err = nil // the end of the run, not a failure
	}
	// Step 3: print the press counts. The error goes out scrubbed.
	p.mu.Lock()
	defer p.mu.Unlock()
	p.line(time.Now(), "", fmt.Sprintf("end: presses seen in adverts %d, over the link %d", p.presses["advert"], p.presses["link"]))
	if err != nil {
		return errors.New(p.scrub(err.Error()))
	}
	return nil
}

// printer joins the scan reports and the link reads, and prints them. Its methods are safe for concurrent use.
type printer struct {
	mu      sync.Mutex
	w       io.Writer
	addr    string    // the display under test: in memory only
	name    string    // its name: in memory only, for scrub
	found   ble.Found // its last scan report, to connect with no second scan
	other   bool      // another display was seen
	track   map[string]*tracker
	bad     map[string]bool // an unreadable report was printed for this source
	reports map[string]int  // per source, since the last status line
	presses map[string]int  // per source, in the whole run
	volts   volts
}

// newPrinter gives a printer that writes to w.
func newPrinter(w io.Writer) *printer {
	return &printer{w: w, track: map[string]*tracker{"advert": newTracker(), "link": newTracker()},
		bad: map[string]bool{}, reports: map[string]int{}, presses: map[string]int{}}
}

// run scans, and holds or cycles a link, until ctx ends.
func (p *printer) run(ctx context.Context, hold bool, cycle, poll time.Duration) error {
	if !hold && cycle == 0 {
		return p.scan(ctx)
	}
	scanFor := cycle
	if hold {
		scanFor = 5 * time.Second // the same scan time as ble.Open
	}
	for {
		// Step 1: scan, then open a link to the display.
		sctx, cancel := context.WithTimeout(ctx, scanFor)
		err := p.scan(sctx) // one process can run one scan: it ends before the connect
		cancel()
		if err != nil || ctx.Err() != nil {
			return err
		}
		p.note("link: connect")
		dev, err := p.open()
		if err != nil {
			if hold || ctx.Err() != nil {
				return err
			}
			p.note("link failed: " + err.Error())
			continue
		}
		p.note("link: open")
		// Step 2: read over the link until it ends. A held link scans at the same time.
		var lctx context.Context
		var lcancel context.CancelFunc
		if hold {
			lctx, lcancel = context.WithCancel(ctx)
		} else {
			lctx, lcancel = context.WithTimeout(ctx, linkFor)
		}
		done := make(chan struct{})
		go func() { p.poll(lctx, dev, poll); close(done) }()
		if hold {
			err = p.scan(ctx) // the scan while the link is held
			lcancel()
		}
		<-lctx.Done()
		lcancel()
		<-done
		// Step 3: close the link. A cycle starts again.
		if cerr := dev.Close(); cerr != nil {
			p.note("link close: " + cerr.Error())
		}
		p.note("link: closed")
		if hold || ctx.Err() != nil {
			return err
		}
	}
}

// scan reports the adverts of the first display it sees until ctx ends.
func (p *printer) scan(ctx context.Context) error {
	return ble.Scan(ctx, func(f ble.Found) {
		p.mu.Lock()
		if p.addr == "" {
			p.addr = f.Address
		}
		mine := f.Address == p.addr
		if mine {
			p.found = f
			if f.Name != "" {
				p.name = f.Name
			}
		} else if !p.other {
			p.other = true
			p.line(time.Now(), "", "another display is in range: this test ignores it")
		}
		p.mu.Unlock()
		if mine {
			p.report("advert", f.MSD)
		}
	})
}

// open connects to the display of the last scan report, as ble.Open does after its scan.
func (p *printer) open() (*opendisplay.Device, error) {
	p.mu.Lock()
	f := p.found
	p.mu.Unlock()
	if f.Address == "" {
		return nil, ble.ErrNotFound
	}
	dev, err := ble.OpenFound(f, "") // it closes the link on an error
	if err != nil {
		return nil, err
	}
	// as stillboard does: ReadConfig sets the session timeout, so the session renews before the display ends it
	_, _ = dev.ReadConfig()
	return dev, nil
}

// poll reads the advert data over the link every d until ctx ends or a read fails. With d 0 it only waits.
func (p *printer) poll(ctx context.Context, dev *opendisplay.Device, d time.Duration) {
	if d <= 0 {
		<-ctx.Done()
		return
	}
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		msd, err := dev.ReadMSD()
		if err != nil {
			if ctx.Err() == nil {
				p.note("link read failed: " + err.Error())
			}
			return
		}
		p.report("link", msd)
	}
}

// report parses one copy of the advert data from src ("advert" or "link") and prints its changes.
func (p *printer) report(src string, msd []byte) {
	now := time.Now()
	a, err := advert.Parse(msd)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.reports[src]++
	if err != nil {
		if !p.bad[src] {
			p.bad[src] = true
			p.line(now, src, "not readable: "+err.Error())
		}
		return
	}
	p.volts.add(a)
	for _, c := range p.track[src].feed(a, now) {
		if !shown(c) {
			continue
		}
		if c.Kind == press {
			p.presses[src]++
		}
		p.line(now, src, c.String())
	}
}

// status prints the report counts and the battery median every d.
func (p *printer) status(ctx context.Context, d time.Duration) {
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			p.mu.Lock()
			s := fmt.Sprintf("status: %d advert reports, %d link reads in %s", p.reports["advert"], p.reports["link"], d)
			if mv, n := p.volts.median(); n > 0 {
				s += fmt.Sprintf("; battery %d mV, median of %d publishes", mv, n)
			}
			clear(p.reports)
			p.line(now, "", s)
			p.mu.Unlock()
		}
	}
}

// note prints s as one line with no source.
func (p *printer) note(s string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.line(time.Now(), "", s)
}

// line prints one scrubbed line. Hold p.mu.
func (p *printer) line(at time.Time, src, s string) {
	fmt.Fprintf(p.w, "%s  %-6s  %s\n", at.Format("15:04:05.000"), src, p.scrub(s))
}

// macLike is a MAC address with separators, or 12 hex digits in a row (the key file name).
var macLike = regexp.MustCompile(`(?i)([0-9a-f]{2}[:_-]){5}[0-9a-f]{2}|[0-9a-f]{12}`)

// scrub gives s with the name, the address of the display and every MAC address as "<display>". Hold p.mu.
func (p *printer) scrub(s string) string {
	// ble.Redact hides the address in a form that is no MAC, as the UUID of macOS; the rules below hide more
	s = ble.Redact(errors.New(s), ble.Found{Address: p.addr}).Error()
	if p.name != "" {
		// invalid bytes of the name can join a byte next to them into one rune, which the pattern misses: a raw copy first
		if !utf8.ValidString(p.name) {
			s = strings.ReplaceAll(s, p.name, "<display>")
		}
		// the advert name is raw bytes: each invalid byte goes as U+FFFD, which matches that byte in s
		s = regexp.MustCompile("(?i)"+regexp.QuoteMeta(string([]rune(p.name)))).ReplaceAllLiteralString(s, "<display>")
	}
	return macLike.ReplaceAllLiteralString(s, "<display>")
}
