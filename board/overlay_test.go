package board

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/internal/golden"
)

func inkCount(c *screen.Canvas) int {
	n := 0
	for _, p := range c.Pix {
		n += int(p)
	}
	return n
}

func TestShade(t *testing.T) {
	c := screen.NewSize(8, 8, false)
	shade(c, 0.40)
	if n := inkCount(c); n != 24 {
		t.Errorf("white 8x8: %d ink pixels, want 24", n)
	}
	c.Fill(c.Bounds(), screen.Black, 0)
	shade(c, 0.40)
	if n := inkCount(c); n != 64 {
		t.Errorf("black 8x8: %d ink pixels, want 64", n)
	}
}

func TestOverlayGolden(t *testing.T) {
	for _, s := range []image.Point{{800, 480}, {400, 300}, {296, 128}, {480, 800}, {300, 400}, {128, 296}} {
		c := screen.NewSize(s.X, s.Y, false)
		Frame(c, fixture(t), now, true, false)
		golden.Check(t, c, fmt.Sprintf("overlay-%dx%d.png", s.X, s.Y))
	}
	for _, tc := range []struct{ name, msg, blockedBy string }{
		{"path", "approve Edit: /work/app/src/routes/settings/members/page.tsx", "approval"},
		{"empty", "", "question"},
		// "should I delete the old table and rebuild the index from the backup, or keep both until the review?"
		{"cjk-question", "\u6211\u5E94\u8BE5\u5220\u9664\u65E7\u8868\u5E76\u4ECE\u5907\u4EFD\u91CD\u5EFA\u7D22\u5F15\u5417\uFF0C\u8FD8\u662F\u5728\u5BA1\u67E5\u4E4B\u524D\u4E24\u8005\u90FD\u4FDD\u7559\uFF1F", "question"},
	} {
		m := fixture(t)
		a := *m.Overlay
		a.Message, a.BlockedBy = tc.msg, tc.blockedBy
		m.Overlay = &a
		c := screen.NewSize(800, 480, false)
		Frame(c, m, now, true, false)
		golden.Check(t, c, "overlay-"+tc.name+"-800x480.png")
	}
}

func TestOverlayHeadStaysInBox(t *testing.T) {
	m := fixture(t)
	// 100x300: box (8,20)-(92,280), head line y 37 to 58; 100x100: one-line box (8,24)-(92,76), line y 41 to 62
	for _, tc := range []struct{ h, top int }{{300, 37}, {100, 41}} {
		c := screen.NewSize(100, tc.h, false)
		overlayBox(c, *m.Overlay, labelOf(m, *m.Overlay, bold21), m.MoreNeedYou, now, true, false)
		for y := tc.top; y < tc.top+21; y++ {
			for _, x := range []int{6, 7, 92, 93} {
				if c.ColorIndexAt(x, y) == 1 {
					t.Errorf("100x%d: ink outside the box at (%d, %d)", tc.h, x, y)
				}
			}
		}
	}
}

// shows reports whether c shows s, and nothing else, in the line of st from (x, top) to x1.
func shows(c *screen.Canvas, x, top, x1 int, st screen.Style, s string) bool {
	want := screen.NewSize(c.Bounds().Dx(), c.Bounds().Dy(), false)
	drawText(want, x, top, st, s)
	for y := top; y < top+st.LineHeight; y++ {
		for i := x; i < x1; i++ {
			if c.ColorIndexAt(i, y) != want.ColorIndexAt(i, y) {
				return false
			}
		}
	}
	return true
}

// TestOverlayLines checks single lines of the overlay: the head shows the full label and the age, a one-line box adds
// "needs you" when it fits, and the folder line takes the second place under a one-line question.
func TestOverlayLines(t *testing.T) {
	m := fixture(t)
	head := *m.Overlay
	short := head
	short.Name, short.StateAt = "ab", now.Add(-4*time.Minute).UnixNano()
	empty := head
	empty.Message, empty.BlockedBy = "", "question"
	for _, tc := range []struct {
		name       string
		a          agents.Agent
		w, h       int
		x, top, x1 int
		st         screen.Style
		want       string
	}{
		// box (20,20)-(380,280): the head text starts at x 72, top 37, and stops at x 360
		{"head", head, 400, 300, 72, 37, 360, bold21, "release prep  4m"},
		// one-line box (20,34)-(380,86): the text starts at x 72, top 51
		{"one line", short, 400, 120, 72, 51, 360, bold21, "ab needs you 4m"},
		// box (90,110)-(710,370): the folder line under one question line, top 208
		{"folder up", empty, 800, 480, 110, 208, 690, screen.LabelBase, "in " + head.Folder()},
	} {
		c := screen.NewSize(tc.w, tc.h, false)
		overlayBox(c, tc.a, labelOf(m, tc.a, bold21), 0, now, true, false)
		if !shows(c, tc.x, tc.top, tc.x1, tc.st, tc.want) {
			t.Errorf("%s: the line is not %q", tc.name, tc.want)
		}
	}
}

func TestOverlayOneLine(t *testing.T) {
	c := screen.NewSize(296, 128, false)
	Frame(c, fixture(t), now, true, false)
	// one-line box (20,38)-(276,90): a 3 px border, paper inside, the text from x 72, top 55
	if c.ColorIndexAt(148, 38) != 1 || c.ColorIndexAt(148, 41) != 0 || c.ColorIndexAt(148, 86) != 0 {
		t.Error("no one-line box in the middle row")
	}
	if !shows(c, 72, 55, 272, bold21, "release prep 4m") {
		t.Error("the one-line box does not show the label and the age")
	}
}

func TestOverlayNoFolder(t *testing.T) {
	m := fixture(t)
	// the folder line: x 110 and top 208 under a one-line question, top 250 under two; x 122 and top 256 in the
	// command box, right of its border
	for _, tc := range []struct {
		msg    string
		x, top int
	}{{"", 110, 208}, {"should I delete the old table and rebuild the index from the backup, or keep both?", 110, 250},
		{"approve Bash: git push origin main", 122, 256}} {
		a := *m.Overlay
		a.Message, a.BlockedBy, a.Cwd = tc.msg, "approval", ""
		c := screen.NewSize(800, 480, false)
		overlayBox(c, a, labelOf(m, a, bold21), 0, now, true, false)
		if !shows(c, tc.x, tc.top, 680, screen.LabelBase, "") {
			t.Errorf("message %q: a folder line shows at top %d with no folder", tc.msg, tc.top)
		}
	}
}

func TestLineText(t *testing.T) {
	for _, tc := range []struct{ label, age, want string }{
		{"ab", "4m", "ab needs you 4m"},
		{"ab", "", "ab needs you"},
	} {
		if l, r := lineText(tc.label, tc.age, 1000); l != tc.label || l+r != tc.want {
			t.Errorf("lineText(%q, %q) = %q, %q, want %q", tc.label, tc.age, l, r, tc.want)
		}
	}
	if l, r := lineText("a-long-agent-name", "4m", 150); strings.Contains(r, "needs you") || r != " 4m" || !strings.HasSuffix(l, "...") {
		t.Errorf("narrow room: %q, %q", l, r)
	}
}

// nur is an Arabic name (noon, waw, reh).
const nur = "\u0646\u0648\u0631"

func TestOverlayArabicLabelFirst(t *testing.T) {
	a := *fixture(t).Overlay // waits 4m
	wl := textWidth(bold21, nur)
	// head, 400x300: "NEEDS YOU" fits, so the label and the age end at x 360; one-line boxes: the text starts at x 72
	for _, tc := range []struct {
		w, h, x, top int
		rest         string
	}{
		{400, 300, 360 - wl - ageWidth("  4m"), 37, "  4m"},
		{296, 128, 72, 55, " 4m"},
		{400, 120, 72, 51, " needs you 4m"},
	} {
		c := screen.NewSize(tc.w, tc.h, false)
		overlayBox(c, a, nur, 0, now, true, false)
		if !shows(c, tc.x, tc.top, tc.x+wl, bold21, nur) || !shows(c, tc.x+wl, tc.top, tc.w-40, bold21, tc.rest) {
			t.Errorf("%dx%d: want the label, then %q", tc.w, tc.h, tc.rest)
		}
	}
}

func TestOverlayUnmasked(t *testing.T) {
	m := fixture(t)
	a := *m.Overlay
	a.Message, a.BlockedBy = "approve Bash: deploy --token=ghp_a1B2c3D4e5F6g7H8i9J0", "approval"
	masked := screen.NewSize(800, 480, false)
	overlayBox(masked, a, labelOf(m, a, bold21), 0, now, true, false)
	plain := screen.NewSize(800, 480, false)
	overlayBox(plain, a, labelOf(m, a, bold21), 0, now, false, false)
	// The command box of the 800x480 overlay: the overlay rect starts at (90, 110); the box is at x+0, y+110 to y+170.
	box := image.Rect(110, 220, 690, 280)
	same := true
	for y := box.Min.Y; y < box.Max.Y && same; y++ {
		for x := box.Min.X; x < box.Max.X; x++ {
			if masked.Pix[y*masked.Stride+x] != plain.Pix[y*plain.Stride+x] {
				same = false
				break
			}
		}
	}
	if same {
		t.Error("the mask switch changes no pixel in the command box")
	}
}

// The last line names the green button only when the panel has buttons, in the longest form that fits the box.
func TestOverlayActLine(t *testing.T) {
	cases := []struct {
		w, h, x, top, x1 int
		buttons          bool
		want             string
	}{
		{800, 480, 110, 330, 690, false, "Review it on the machine."},
		{800, 480, 110, 330, 690, true, "Press green to go to the pane, or review it on the machine."},
		{480, 800, 40, 490, 440, true, "Press green to go to the pane."},
		{300, 400, 40, 290, 260, true, "Green: go to the pane."},
	}
	for _, tc := range cases {
		c := screen.NewSize(tc.w, tc.h, false)
		Frame(c, fixture(t), now, true, tc.buttons)
		if !shows(c, tc.x, tc.top, tc.x1, screen.LabelBase, tc.want) {
			t.Errorf("%dx%d buttons %v: the last line is not %q", tc.w, tc.h, tc.buttons, tc.want)
		}
	}
}

// A question in a script that the fonts do not have shows a short English text, not an empty line.
func TestOverlayQuestionNoGlyph(t *testing.T) {
	ink := func(msg string) (n int) {
		c := screen.NewSize(800, 480, false)
		overlayBox(c, agents.Agent{Window: "w", Message: msg}, "web", 0, now, true, false)
		for y := 110 + 60; y < 110+96; y++ { // the question line
			for x := 110; x < 690; x++ {
				n += int(c.ColorIndexAt(x, y))
			}
		}
		return
	}
	if h, th := ink("क्या मैं जारी रखूँ"), ink("ดำเนินการต่อไหม"); h == 0 || h != th { // both show the same English text
		t.Errorf("ink: Hindi %d, Thai %d", h, th)
	}
}

// An age must not push out the whole name: a bare "..." names nobody.
func TestHeadKeepsName(t *testing.T) {
	room := textWidth(bold21, "  1h") + textWidth(bold21, "...") + 1
	if _, name, _ := headText("review 119", "1h", room); name == "..." || name == "" {
		t.Errorf("the head names nobody: %q", name)
	}
}
