// Package app is the desktop app: a MyGo window and a tray icon over the loop, in one process.
package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/board"
	"github.com/cr2007/stillboard/config"
	"github.com/cr2007/stillboard/display"
	"github.com/cr2007/stillboard/loop"
	"github.com/cr2007/stillboard/views"
	"github.com/egoist/mygo"
)

// Status is the state that the window shows.
type Status struct {
	Link       string // "idle" (no try yet), "connecting", "connected", "not_found", "failed"
	Busy       string // "", "send", "full", "chirp", "volume": the action that runs now
	Error      string // the last failure in plain words; "" after a good try
	Detail     string // the scrubbed error text behind Error; "" when Error has no other text
	Refused    string // why the display refused the last chirp or volume, in plain words; "" when it did not
	Name       string // display name; "" before the first connect
	Mode       string // config display.mode
	BatteryMV  int    // 0 for no reading
	BatteryPct int    // -1 when the chemistry is not known
	BatteryAt  int64  // unix ms of the reading
	Frame      Frame  // the last sent frame; empty before the first send
	View       string // the view on the display: agents, contributions, repos, stocks or mashup
	ConfigRev  string // the revision of config.json at this status: the window reads the settings again when it changes
}

// Frame is one board frame for the preview.
type Frame struct {
	PNG     string // data URL of the 1-bit frame as painted: the canvas size, turned as the person sees the display
	W, H    int
	At      int64   // unix ms of the paint
	Refresh string  // "full", "partial", "unchanged"
	Secs    float64 // send time
}

// StatusChanged gives the window the new status after each change.
var StatusChanged = mygo.NewEvent[Status]("status")

// sendStatus gives the window a status. A test replaces it.
var sendStatus = StatusChanged.Broadcast

// Service is what the window calls. Every method is safe from any goroutine.
type Service struct {
	path string // config.json
	list func(context.Context) ([]agents.Agent, error)
	cmds chan loop.Command
	send sync.Mutex // one status event at a time: the window never gets an old status after a new one

	mu    sync.Mutex
	file  config.File // the window's reader of config.json; the loop has its own
	st    Status
	size  display.Size
	addr  string
	frame *image.Paletted // the frame of st.Frame
	views *views.Set      // the data views of the loop; nil before its first status
	page  int             // the board page on the display
	lost  *lostAlarm      // nil in the tests that do not need it
	tray  *trayState      // nil when there is no tray
}

// newService makes the service of the config file path. list gives the agents for the preview.
func newService(path string, list func(context.Context) ([]agents.Agent, error), size display.Size) *Service {
	return &Service{path: path, list: list, cmds: make(chan loop.Command, 8), file: config.File{Path: path},
		st: Status{Link: "idle", BatteryPct: -1}, size: size}
}

// Status gives the current status.
func (s *Service) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st
}

// Config gives the config file, or the last good config when the file is not valid.
func (s *Service) Config() config.Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, _ := s.file.Get()
	return c
}

// ConfigError gives the error of the config file, or "" when the file is valid or missing.
func (s *Service) ConfigError() string {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil { // the file can hold good settings: a save must not replace it
		return err.Error()
	}
	c, err := config.Parse(b)
	if err != nil {
		return strings.TrimPrefix(err.Error(), "config: ")
	}
	if c.Newer() {
		return config.NewerText
	}
	return ""
}

// errChanged is the error of a save that was made from an old read of the file. The window reads again and retries.
var errChanged = errors.New("the settings file changed; try again")

// ConfigRev gives the revision of the config file: the window reads it before it reads the config, and gives it back
// to [Service.SaveConfig].
func (s *Service) ConfigRev() string { return fileRev(s.path) }

// fileRev gives a short hash of the file at path, or "" when it cannot be read.
func fileRev(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:8])
}

// SaveConfig checks c, writes it to the config file and tells the loop to read it. rev is the [Service.ConfigRev] from
// before c was read. When the file has changed since, nothing is written and the error says "changed": a hand edit or
// a volume that came in between is not lost.
func (s *Service) SaveConfig(c config.Config, rev string) error {
	s.mu.Lock()
	err := errChanged
	if rev == fileRev(s.path) {
		err = s.save(c)
	}
	if err == nil {
		s.reload()
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	setTheme(c.App.Theme) // not under s.mu: SetSource waits for the main thread, and a tray click waits for s.mu
	return nil
}

// reload tells the loop to read config.json again. The caller holds s.mu.
func (s *Service) reload() {
	select {
	case s.cmds <- loop.Command{Do: "config"}:
	default: // a full queue only delays it: the loop sees the new file at its next pass
	}
}

// setTheme makes the window theme the app.theme value v.
func setTheme(v string) {
	if src := themeSource(v); src != mygo.Theme.Source() { // SetSource runs on the main thread by itself
		mygo.Theme.SetSource(src)
	}
}

// save checks c and writes it to the config file. The caller holds s.mu.
func (s *Service) save(c config.Config) error {
	msg := s.ConfigError()
	if msg == config.NewerText { // a save would drop the fields of the newer program
		return errors.New(msg)
	}
	if msg != "" { // a save would overwrite a file that the person must fix
		//lint:ignore ST1005 the window shows this error to the person as a whole sentence
		return fmt.Errorf("The settings file has an error: %s. Fix the file, then try again.", msg)
	}
	c.Version = config.Version
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if _, err := config.Parse(b); err != nil {
		return errors.New(strings.TrimPrefix(err.Error(), "config: "))
	}
	if err := config.WriteFile(s.path, append(b, '\n')); err != nil {
		return err
	}
	s.file.Stale() // a write with the same size in the same mod time tick is not missed
	return nil
}

// themeSource maps the app.theme value to the MyGo theme source. Config.Parse allows only these three values.
func themeSource(v string) mygo.ThemeSource {
	switch v {
	case "light":
		return mygo.ThemeLight
	case "dark":
		return mygo.ThemeDark
	}
	return mygo.ThemeSystem
}

// ConfigPath gives the path of the config file.
func (s *Service) ConfigPath() string { return s.path }

// SendNow sends the board now. The result comes in a status event.
func (s *Service) SendNow() error { return s.queue(loop.Command{Do: "send"}) }

// FullRefresh sends the board now with a full refresh. The result comes in a status event.
func (s *Service) FullRefresh() error { return s.queue(loop.Command{Do: "full"}) }

// TestChirp plays the chirp on the display. The result comes in a status event.
func (s *Service) TestChirp() error { return s.queue(loop.Command{Do: "chirp"}) }

// ApplyVolume saves alerts.volume and writes it to the display, which restarts. The result comes in a status event.
func (s *Service) ApplyVolume(v int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, _ := s.file.Get() // under s.mu: a SaveConfig in between is not lost
	c.Alerts.Volume = v
	if len(s.cmds) == cap(s.cmds) { // else the file gets the volume and the display does not
		return errFull
	}
	if err := s.save(c); err != nil {
		return err
	}
	s.cmds <- loop.Command{Do: "volume", Volume: v} // there is room: every send holds s.mu; the loop reads config.json again for it
	return nil
}

// Preview paints the view that is on the display now: the agent board, a data view or the mashup. With overlay true
// and no agent that waits, it adds a sample overlay.
func (s *Service) Preview(overlay bool) Frame {
	// Step 1: read the display state and the agents.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s.mu.Lock()
	size, set, name, page := s.size, s.views, s.st.View, s.page
	s.mu.Unlock()
	mask := s.Config().Board.MaskSecrets
	now := time.Now()
	w, h := size.Canvas()
	cv := screen.NewSize(w, h, false)
	list, err := s.list(ctx)
	// Step 2: build the agent rows, with a sample overlay when asked.
	m := agents.Build(list, now)
	m.Page = page
	if overlay && m.Overlay == nil {
		m.Overlay = &agents.Agent{Window: "sample", Name: "sample", State: "needs_input",
			StateAt: now.Add(-time.Minute).UnixNano(), Message: "Do you want to run this command?"}
	}
	// Step 3: paint the view on the display: a data view or the mashup, else the tuios notice or the board.
	var v views.View
	if set != nil && name != "agents" {
		v = set.View(name, views.Agents{M: m, Down: err != nil})
	}
	switch {
	case v != nil:
		views.Frame(cv, v, now)
		board.PaintOverlay(cv, m, now, mask, size.Buttons)
	case err != nil:
		board.Notice(cv, board.DownNotice, now)
	default:
		board.Frame(cv, m, now, mask, size.Buttons)
	}
	return frameOf(cv.Paletted, now, "", 0)
}

// NextView shows the next view that is on, with a full refresh. The result comes in a status event.
func (s *Service) NextView() error { return s.queue(loop.Command{Do: "next"}) }

// PrevView shows the view before the current one, with a full refresh. The result comes in a status event.
func (s *Service) PrevView() error { return s.queue(loop.Command{Do: "prev"}) }

// ShowView shows the view name when it is on, with a full refresh. The result comes in a status event.
func (s *Service) ShowView(name string) error { return s.queue(loop.Command{Do: "show", View: name}) }

// BuiltViews gives the names of the views that this program can show, in the default order.
func (s *Service) BuiltViews() []string { return views.Built() }

// FetchStocks makes the stocks view ask for every ticker now, one request each. The display keeps the old data until
// the answers come. The result shows on the display and in the status.
func (s *Service) FetchStocks() error { return s.queue(loop.Command{Do: "fetch", View: "stocks"}) }

// stockKey is the form of a stock API key: printable ASCII, no space.
var stockKey = regexp.MustCompile(`^[!-~]{1,128}$`)

// SetStockKey writes the stock API key to its own file next to config.json, mode 0600, and makes the stocks view
// fetch again. An empty key removes the file. The key never goes in config.json, in the status or in a log.
func (s *Service) SetStockKey(key string) error {
	key = strings.TrimSpace(key)
	path := filepath.Join(filepath.Dir(s.path), views.KeyFile)
	if key == "" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if !stockKey.MatchString(key) {
		return errors.New("the key has a space or a character that is not in a key")
	} else if err := config.WriteFile(path, []byte(key)); err != nil { // WriteFile makes the file 0600
		return err
	}
	_ = s.queue(loop.Command{Do: "fetch", View: "stocks"}) // a full queue only delays it: the view fetches at its next time
	return nil
}

// StockKeySet reports whether the stock key file has a key. The window shows only this, never the key.
func (s *Service) StockKeySet() bool {
	st, err := os.Stat(filepath.Join(filepath.Dir(s.path), views.KeyFile))
	return err == nil && st.Size() > 0
}

// Address gives the display address of the last connect, for the eye button only.
func (s *Service) Address() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addr
}

// Quit quits the app. Use it when the desktop has no tray icon.
func (s *Service) Quit() { mygo.App.Quit() }

// OpenAtLogin reports whether the app starts at login.
func (s *Service) OpenAtLogin() bool { return mygo.App.OpenAtLogin() }

// SetOpenAtLogin makes the app start at login, or not.
func (s *Service) SetOpenAtLogin(on bool) error { return mygo.App.SetOpenAtLogin(on) }

// errFull is the error of a command when the loop queue is full.
var errFull = errors.New("too many actions wait; try again later")

// queue gives the loop a command, with no wait.
func (s *Service) queue(c loop.Command) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case s.cmds <- c:
		return nil
	default:
		return errFull
	}
}

// update takes a status from the loop, on the loop goroutine, and gives it to the window.
func (s *Service) update(ls loop.Status) {
	rev := fileRev(s.path) // before s.mu: no file read under the lock
	s.mu.Lock()
	st := Status{Link: ls.Link, Busy: ls.Busy, Error: ls.Err, Detail: ls.Detail, Refused: ls.Refused, Name: ls.Name, Mode: ls.Mode,
		BatteryMV: ls.Battery.MV, BatteryPct: ls.BatteryPct, Frame: s.st.Frame, View: ls.View, ConfigRev: rev}
	if !ls.Battery.At.IsZero() {
		st.BatteryAt = ls.Battery.At.UnixMilli()
	}
	if ls.Frame != s.frame { // encode each frame once
		s.frame = ls.Frame
		st.Frame = frameOf(ls.Frame, ls.FrameAt, ls.Refresh, ls.Secs)
	}
	s.st, s.size, s.addr, s.views, s.page = st, ls.Size, ls.Address, ls.Views, ls.Page
	s.mu.Unlock()
	if s.lost != nil {
		s.lost.link(st.Link)
	}
	s.publish()
	if s.tray != nil { // not under s.mu: the tray waits for the main thread, and a tray click waits for s.mu
		s.tray.update(ls)
	}
}

// watch reads config.json each second until ctx ends. A new rev goes to the window and the loop at once, because the
// loop reports no status for most hand edits.
func (s *Service) watch(ctx context.Context) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		rev := fileRev(s.path) // before s.mu: no file read under the lock
		s.mu.Lock()
		changed := rev != "" && rev != s.st.ConfigRev // "": no file to read, and the window ignores that rev
		if changed {
			s.st.ConfigRev = rev
			s.file.Stale() // also a hand edit with the same size in the same mod time tick
			s.reload()
		}
		s.mu.Unlock()
		if changed {
			s.publish()
		}
	}
}

// publish applies app.theme, which a hand edit can change, and gives the window the status of now.
func (s *Service) publish() {
	setTheme(s.Config().App.Theme)
	s.send.Lock()
	defer s.send.Unlock()
	_ = sendStatus(s.Status())
}

// fail shows an error that ended the loop. It runs on the goroutine of the loop, after its end.
func (s *Service) fail(err error) {
	s.mu.Lock()
	s.st.Link, s.st.Busy, s.st.Error, s.st.Detail = "failed", "", err.Error(), ""
	s.mu.Unlock()
	s.publish()
	if s.tray != nil { // no loop: the counts of the agents are not known any more
		s.tray.update(loop.Status{Link: "failed"})
	}
}

// frameOf encodes p, a frame as painted, as a PNG data URL. A nil p gives an empty Frame.
func frameOf(p *image.Paletted, at time.Time, refresh string, secs float64) Frame {
	if p == nil {
		return Frame{}
	}
	var b bytes.Buffer
	if png.Encode(&b, p) != nil {
		return Frame{}
	}
	return Frame{PNG: "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes()),
		W: p.Rect.Dx(), H: p.Rect.Dy(), At: at.UnixMilli(), Refresh: refresh, Secs: secs}
}
