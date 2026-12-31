package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/synctest"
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

func TestSaveConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stillboard", "config.json")
	s := newService(path, nil, display.DefaultSize)
	c := config.Default()
	c.Alerts.Volume = 99
	if err := s.SaveConfig(c, s.ConfigRev()); err == nil || !strings.Contains(err.Error(), "alerts.volume") {
		t.Fatalf("SaveConfig(volume 99) = %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("a bad config was written: %v", err)
	}
	c.Alerts.Volume, c.Display.Mode = 20, "held"
	if err := s.SaveConfig(c, s.ConfigRev()); err != nil {
		t.Fatal(err)
	}
	if got := s.Config(); got.Display.Mode != "held" || got.Alerts.Volume != 20 {
		t.Errorf("Config() = %+v", got)
	}
	if err := s.ApplyVolume(0); err == nil {
		t.Error("ApplyVolume(0) = nil")
	}
	if err := s.ApplyVolume(30); err != nil {
		t.Fatal(err)
	}
	var got []loop.Command
	for len(s.cmds) > 0 {
		got = append(got, <-s.cmds)
	}
	want := []loop.Command{{Do: "config"}, {Do: "volume", Volume: 30}} // one command for the volume
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("commands %+v, want %+v", got, want)
	}
	if s.Config().Alerts.Volume != 30 {
		t.Errorf("volume %d, want 30", s.Config().Alerts.Volume)
	}
}

// The status has each field of the loop status and the frame as a PNG. An error that ends the loop shows as a failed
// link with no action busy.
func TestUpdate(t *testing.T) {
	s := newService("", nil, display.DefaultSize)
	p := image.NewPaletted(image.Rect(0, 0, 800, 480), color.Palette{color.White, color.Black})
	p.Pix[3] = 1
	s.update(loop.Status{Link: "connected", Name: "Board1A2B", Address: "AA:BB:CC:DD:EE:FF", Mode: "held",
		Battery: display.Battery{MV: 3730, At: time.UnixMilli(7)}, BatteryPct: 47,
		Frame: p, FrameAt: time.UnixMilli(5), Refresh: "partial", Secs: 1.5, View: "repos", Busy: "send"})
	st := s.Status()
	f := st.Frame
	if st.Link != "connected" || st.Name != "Board1A2B" || st.Mode != "held" || st.BatteryMV != 3730 || st.BatteryPct != 47 ||
		st.BatteryAt != 7 || st.View != "repos" || st.Busy != "send" ||
		f.W != 800 || f.H != 480 || f.At != 5 || f.Refresh != "partial" || f.Secs != 1.5 {
		t.Fatalf("status %+v", st)
	}
	if s.Address() != "AA:BB:CC:DD:EE:FF" {
		t.Errorf("Address() = %q", s.Address())
	}
	if q := decodeFrame(t, f); q.Bounds() != p.Bounds() || q.Pix[3] != 1 || len(q.Palette) != 2 {
		t.Errorf("frame PNG %v, %d colors", q.Bounds(), len(q.Palette))
	}
	s.update(loop.Status{Link: "failed", Err: "the link is lost", Detail: "write: EOF", Refused: "no buzzer", Frame: p, BatteryPct: -1})
	if st := s.Status(); st.Frame != f || st.Error != "the link is lost" || st.Detail != "write: EOF" || st.Refused != "no buzzer" || st.BatteryAt != 0 {
		t.Errorf("status %+v, want the same frame", st)
	}
	s.update(loop.Status{Link: "connected", Busy: "send", Name: "Board1A2B", Detail: "old", BatteryPct: -1})
	s.fail(errors.New("the display is not monochrome"))
	if st := s.Status(); st.Link != "failed" || st.Busy != "" || st.Error != "the display is not monochrome" || st.Detail != "" || st.Name != "Board1A2B" {
		t.Fatalf("after fail: status %+v", st)
	}
}

// decodeFrame gives the image of the PNG data URL of f.
func decodeFrame(t *testing.T, f Frame) *image.Paletted {
	t.Helper()
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(f.PNG, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	p, ok := img.(*image.Paletted)
	if !ok {
		t.Fatalf("frame PNG is a %T, want *image.Paletted", img)
	}
	return p
}

func TestPreview(t *testing.T) {
	list := func(context.Context) ([]agents.Agent, error) {
		return []agents.Agent{{Window: "a", Name: "a", State: "working", StateAt: time.Now().UnixNano()}}, nil
	}
	s := newService(filepath.Join(t.TempDir(), "config.json"), list, display.DefaultSize)
	plain, overlay := s.Preview(false), s.Preview(true)
	if plain.W != 800 || plain.H != 480 || plain.PNG == "" || overlay.PNG == plain.PNG {
		t.Errorf("Preview: %dx%d, overlay differs: %v", plain.W, plain.H, overlay.PNG != plain.PNG)
	}
}

// boxView is a data view for the preview test: a black box under its title bar.
type boxView struct{}

func (boxView) Fetch(context.Context, time.Time) error { return nil }
func (boxView) Next(now time.Time) time.Time           { return now.Add(time.Hour) }
func (boxView) Bar(time.Time) (string, string)         { return "Stocks", "close Mon 7 Dec" }
func (boxView) Paint(c *screen.Canvas, box image.Rectangle, _ time.Time) {
	c.Fill(box.Inset(20), screen.Black, 0)
}

func init() { views.Register("stocks", func(config.View, string) views.View { return boxView{} }) }

// The preview paints the view on the display: here a data view, with the sample overlay over it.
func TestPreviewDataView(t *testing.T) {
	list := func(context.Context) ([]agents.Agent, error) { return nil, nil }
	s := newService(filepath.Join(t.TempDir(), "config.json"), list, display.DefaultSize)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	set := views.NewSet(t.TempDir(), make(chan string, 1), log.New(io.Discard, "", 0))
	set.Sync(ctx, []config.View{{Name: "stocks", On: true}})
	s.update(loop.Status{View: "stocks", Views: set, Size: display.DefaultSize})
	want := screen.NewSize(800, 480, false)
	views.Frame(want, boxView{}, time.Now())
	plain := s.Preview(false)
	if plain.PNG != frameOf(want.Paletted, time.Time{}, "", 0).PNG {
		t.Error("the preview is not the data view")
	}
	if s.Preview(true).PNG == plain.PNG {
		t.Error("no sample overlay over the data view")
	}
}

// ApplyVolume needs one free place in the queue before it writes the file.
func TestApplyVolumeFullQueue(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := newService(path, nil, display.DefaultSize)
	for range cap(s.cmds) - 1 {
		s.cmds <- loop.Command{Do: "send"}
	}
	if err := s.ApplyVolume(30); err != nil {
		t.Fatal(err)
	}
	if err := s.ApplyVolume(40); err == nil {
		t.Fatal("ApplyVolume with a full queue = nil")
	}
	if v := s.Config().Alerts.Volume; v != 30 {
		t.Errorf("volume in the file %d, want 30", v)
	}
	var last loop.Command
	for len(s.cmds) > 0 {
		last = <-s.cmds
	}
	if last != (loop.Command{Do: "volume", Volume: 30}) {
		t.Errorf("last command %+v", last)
	}
}

// The window's reader sees a save with the same size in the same mod time tick.
func TestSaveConfigStale(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := newService(path, nil, display.DefaultSize)
	same := time.Unix(1e9, 0)
	c := config.Default()
	c.Alerts.GapMin = 1
	if err := s.SaveConfig(c, s.ConfigRev()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, same); err != nil {
		t.Fatal(err)
	}
	_ = s.Config()
	c.Alerts.GapMin = 5
	if err := s.SaveConfig(c, s.ConfigRev()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, time.Time{}, same); err != nil {
		t.Fatal(err)
	}
	if g := s.Config().Alerts.GapMin; g != 5 {
		t.Errorf("gap_min %d, want 5", g)
	}
}

// A symlinked config.json stays a symlink; the file it points to gets the config.
func TestSaveConfigSymlink(t *testing.T) {
	dir := t.TempDir()
	real := filepath.Join(dir, "dotfiles", "config.json")
	link := filepath.Join(dir, "config.json")
	if err := os.MkdirAll(filepath.Dir(real), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(real, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	s := newService(link, nil, display.DefaultSize)
	c := config.Default()
	c.Display.Mode = "held"
	if err := s.SaveConfig(c, s.ConfigRev()); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Lstat(link); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("config.json is no longer a symlink: %v", err)
	}
	b, err := os.ReadFile(real)
	if err != nil || !strings.Contains(string(b), `"held"`) {
		t.Fatalf("target = %q, %v", b, err)
	}
}

// A file that does not parse stays as it is: a save or a volume change would overwrite it.
func TestSaveRefusesBadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const bad = `{"alerts": oops`
	if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newService(path, nil, display.DefaultSize)
	for name, err := range map[string]error{"SaveConfig": s.SaveConfig(config.Default(), s.ConfigRev()), "ApplyVolume": s.ApplyVolume(20)} {
		if err == nil || !strings.HasPrefix(err.Error(), "The settings file has an error: ") || !strings.HasSuffix(err.Error(), ". Fix the file, then try again.") {
			t.Errorf("%s = %v", name, err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != bad {
		t.Errorf("the file changed: %q", b)
	}
	if len(s.cmds) != 0 {
		t.Errorf("%d commands queued", len(s.cmds))
	}
}

// A file that cannot be read can hold good settings: a save must refuse it, not replace it with the defaults.
func TestSaveKeepsUnreadableFile(t *testing.T) {
	t.Parallel()
	path := t.TempDir() // a folder in the place of the file: no read works, for root and on Windows too
	s := newService(path, nil, display.DefaultSize)
	if s.ConfigError() == "" {
		t.Error("ConfigError is empty")
	}
	if err := s.SaveConfig(s.Config(), s.ConfigRev()); err == nil || !strings.Contains(err.Error(), "The settings file has an error") {
		t.Errorf("SaveConfig = %v", err)
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Errorf("the path changed: %v, %v", fi, err)
	}
}

func TestConfigError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := newService(path, nil, display.DefaultSize)
	if got := s.ConfigError(); got != "" {
		t.Errorf("missing file: %q", got)
	}
	if err := os.WriteFile(path, []byte(`{"alerts":{"volume":99}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.ConfigError(); got == "" || strings.HasPrefix(got, "config:") {
		t.Errorf("bad file: %q", got)
	}
	if err := s.SaveConfig(config.Default(), s.ConfigRev()); err == nil || strings.Contains(err.Error(), "config: ") {
		t.Errorf("SaveConfig = %v", err)
	}
	if err := os.WriteFile(path, []byte(`{}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := s.ConfigError(); got != "" {
		t.Errorf("good file: %q", got)
	}
}

// TestPreviewRotation: for each rotation the preview is the frame as the person sees it on the desk.
// It must equal the preview of a display with rotation 0 and the same canvas size.
func TestPreviewRotation(t *testing.T) {
	list := func(context.Context) ([]agents.Agent, error) {
		return []agents.Agent{{Window: "a", Name: "a", State: "working", StateAt: time.Now().Add(-time.Minute).UnixNano()}}, nil
	}
	for _, rot := range []int{0, 90, 180, 270} {
		t.Run(fmt.Sprint(rot), func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) { // one fixed time for both paints
				path := filepath.Join(t.TempDir(), "config.json")
				s := display.Size{Width: 800, Height: 480, Rotation: rot}
				w, h := s.Canvas()
				got := newService(path, list, s).Preview(true)
				want := newService(path, list, display.Size{Width: w, Height: h}).Preview(true)
				if got.W != w || got.H != h {
					t.Errorf("rotation %d: preview %dx%d, want %dx%d", rot, got.W, got.H, w, h)
				}
				if g, x := decodeFrame(t, got), decodeFrame(t, want); g.Bounds() != x.Bounds() || !bytes.Equal(g.Pix, x.Pix) {
					t.Errorf("rotation %d: preview is not the painted frame", rot)
				}
			})
		})
	}
}

func TestThemeSource(t *testing.T) {
	for in, want := range map[string]mygo.ThemeSource{
		"light": mygo.ThemeLight, "dark": mygo.ThemeDark, "system": mygo.ThemeSystem, "": mygo.ThemeSystem,
	} {
		if got := themeSource(in); got != want {
			t.Errorf("themeSource(%q) = %q, want %q", in, got, want)
		}
	}
}

// The stock key goes to its own 0600 file next to config.json, never into config.json. An empty key removes it.
func TestStockKey(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "stillboard", "config.json")
	s := newService(path, nil, display.DefaultSize)
	if s.StockKeySet() {
		t.Fatal("a key is set at start")
	}
	for _, bad := range []string{"two words", "line\nbreak", strings.Repeat("k", 129)} {
		if err := s.SetStockKey(bad); err == nil {
			t.Errorf("SetStockKey(%q) = nil", bad)
		}
	}
	if err := s.SetStockKey("  DEMO1234KEY5678 "); err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(dir, "stillboard", "stocks.key")
	st, err := os.Stat(keyPath)
	// Windows reports 0666 for any file; its ACL protects the key there.
	if err != nil || (runtime.GOOS != "windows" && st.Mode().Perm() != 0o600) || !s.StockKeySet() {
		t.Fatalf("key file %v %v", st, err)
	}
	if b, _ := os.ReadFile(keyPath); string(b) != "DEMO1234KEY5678" {
		t.Fatalf("key file holds %q", b)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "DEMO") {
		t.Fatal("the key is in config.json")
	}
	if c := <-s.cmds; c != (loop.Command{Do: "fetch", View: "stocks"}) {
		t.Fatalf("command %+v, want the stocks view to fetch again", c)
	}
	if err := s.SetStockKey(""); err != nil || s.StockKeySet() {
		t.Fatalf("clear: %v, set %v", err, s.StockKeySet())
	}
	if err := s.SetStockKey(""); err != nil {
		t.Fatalf("clear again: %v", err)
	}
}

// Each action goes to the loop as one command. A full queue refuses the action. BuiltViews is in the default order.
func TestCommands(t *testing.T) {
	s := newService("", nil, display.DefaultSize)
	for _, c := range []struct {
		do   func() error
		want loop.Command
	}{
		{s.SendNow, loop.Command{Do: "send"}},
		{s.FullRefresh, loop.Command{Do: "full"}},
		{s.TestChirp, loop.Command{Do: "chirp"}},
		{s.NextView, loop.Command{Do: "next"}},
		{s.PrevView, loop.Command{Do: "prev"}},
		{func() error { return s.ShowView("repos") }, loop.Command{Do: "show", View: "repos"}},
		{s.FetchStocks, loop.Command{Do: "fetch", View: "stocks"}},
	} {
		if err := c.do(); err != nil {
			t.Fatalf("%+v: %v", c.want, err)
		}
		if got := <-s.cmds; got != c.want {
			t.Errorf("command %+v, want %+v", got, c.want)
		}
	}
	for range cap(s.cmds) {
		if err := s.SendNow(); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.SendNow(); err != errFull {
		t.Errorf("SendNow with a full queue = %v, want errFull", err)
	}
	if b := s.BuiltViews(); len(b) < 2 || b[0] != "agents" || b[len(b)-1] != "mashup" {
		t.Errorf("built views %v", b)
	}
}

// With no tuios, the preview of the agent board is the notice.
func TestPreviewNoTuios(t *testing.T) {
	synctest.Test(t, func(t *testing.T) { // one fixed time for both paints
		list := func(context.Context) ([]agents.Agent, error) { return nil, errors.New("tuios is not running") }
		s := newService(filepath.Join(t.TempDir(), "config.json"), list, display.DefaultSize)
		want := screen.NewSize(800, 480, false)
		board.Notice(want, "tuios is not running", time.Now())
		if s.Preview(false).PNG != frameOf(want.Paletted, time.Time{}, "", 0).PNG {
			t.Error("the preview is not the notice")
		}
	})
}

// A save from an old read of the file must not overwrite a hand edit, or a volume, that came in between.
func TestSaveConfigRefusesOldRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	s := newService(path, nil, display.DefaultSize)
	rev, c := s.ConfigRev(), s.Config()
	hand := `{"display":{"mode":"held","refresh_gap_s":120}}`
	if err := os.WriteFile(path, []byte(hand), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveConfig(c, rev); !errors.Is(err, errChanged) || s.Config().Display.RefreshGapS != 120 {
		t.Fatalf("a hand edit in between: SaveConfig = %v, refresh_gap_s %d", err, s.Config().Display.RefreshGapS)
	}
	rev, c = s.ConfigRev(), s.Config()
	if err := s.ApplyVolume(30); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveConfig(c, rev); !errors.Is(err, errChanged) || s.Config().Alerts.Volume != 30 {
		t.Fatalf("a volume in between: SaveConfig = %v, volume %d", err, s.Config().Alerts.Volume)
	}
	if err := s.SaveConfig(s.Config(), s.ConfigRev()); err != nil {
		t.Fatalf("a save from a fresh read: %v", err)
	}
}

// A hand edit of config.json reaches the window in 2 s with no loop status, and the loop is told. The edit keeps the
// size and the mod time: only the content shows it.
func TestWatch(t *testing.T) {
	old := sendStatus
	t.Cleanup(func() { sendStatus = old })
	synctest.Test(t, func(t *testing.T) {
		sent := make(chan Status, 8)
		sendStatus = func(st Status) error { sent <- st; return nil }
		path := filepath.Join(t.TempDir(), "config.json")
		write := func(v string) {
			t.Helper()
			if err := os.WriteFile(path, []byte(v), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Chtimes(path, time.Time{}, time.Unix(1e9, 0)); err != nil {
				t.Fatal(err)
			}
		}
		write(`{"alerts":{"gap_min":1}}`)
		s := newService(path, nil, display.DefaultSize)
		s.update(loop.Status{Link: "connected", BatteryPct: -1}) // the last status of the loop
		<-sent
		go s.watch(t.Context())
		// after gives the watch 2 s and checks the number of statuses and commands that it made.
		after := func(what string, n int) {
			t.Helper()
			time.Sleep(2 * time.Second)
			synctest.Wait()
			if len(sent) != n || len(s.cmds) != n {
				t.Fatalf("%s: %d statuses and %d commands, want %d of each", what, len(sent), len(s.cmds), n)
			}
		}
		after("no edit", 0)
		write(`{"alerts":{"gap_min":5}}`)
		after("a hand edit", 1)
		if st := <-sent; st.ConfigRev != s.ConfigRev() || st.Link != "connected" {
			t.Errorf("status %+v, want rev %s and the loop state", st, s.ConfigRev())
		}
		if c := <-s.cmds; c != (loop.Command{Do: "config"}) {
			t.Errorf("command %+v", c)
		}
		if g := s.Config().Alerts.GapMin; g != 5 {
			t.Errorf("the window reads gap_min %d, want 5", g)
		}
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		after("no file", 0)
	})
}

// A status event that waits does not land after a newer one: the window keeps the newest status.
func TestPublishInOrder(t *testing.T) {
	old := sendStatus
	t.Cleanup(func() { sendStatus = old })
	entered, slow, sent := make(chan struct{}), make(chan struct{}), make(chan string, 2)
	sendStatus = func(st Status) error {
		if st.Link == "connecting" {
			close(entered)
			<-slow
		}
		sent <- st.Link
		return nil
	}
	s := newService(filepath.Join(t.TempDir(), "config.json"), nil, display.DefaultSize)
	go s.update(loop.Status{Link: "connecting", BatteryPct: -1})
	<-entered
	go s.update(loop.Status{Link: "connected", BatteryPct: -1})
	time.Sleep(50 * time.Millisecond) // a second event that does not wait for the first goes out now
	close(slow)
	if got := []string{<-sent, <-sent}; got[1] != "connected" {
		t.Errorf("the window got %q; the last must be the newest", got)
	}
}

// The preview shows the board page that the loop has on the display.
func TestPreviewPage(t *testing.T) {
	list := func(context.Context) ([]agents.Agent, error) {
		var as []agents.Agent
		for i := range 14 {
			as = append(as, agents.Agent{Window: fmt.Sprint("w", i), Name: fmt.Sprint("w", i), State: "idle"})
		}
		return as, nil
	}
	s := newService(filepath.Join(t.TempDir(), "config.json"), list, display.DefaultSize)
	first := s.Preview(false)
	s.update(loop.Status{View: "agents", Page: 1, Size: display.DefaultSize, BatteryPct: -1})
	if s.Preview(false).PNG == first.PNG {
		t.Error("the preview shows page 1, the display shows page 2")
	}
}

// A config of a newer stillboard shows its values, and no save writes it back.
func TestNewerConfigReadOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	const file = `{"version":2,"new_part":1,"display":{"mode":"held"}}`
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newService(path, nil, display.DefaultSize)
	if c := s.Config(); c.Display.Mode != "held" || s.ConfigError() != config.NewerText {
		t.Fatalf("mode %q, error %q", c.Display.Mode, s.ConfigError())
	}
	for _, err := range []error{s.SaveConfig(s.Config(), s.ConfigRev()), s.ApplyVolume(20)} {
		if err == nil || err.Error() != config.NewerText {
			t.Errorf("save: %v", err)
		}
	}
	if b, _ := os.ReadFile(path); string(b) != file {
		t.Errorf("the file changed: %s", b)
	}
}
