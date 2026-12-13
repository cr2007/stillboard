package board

import (
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/internal/golden"
)

func TestStylesHaveFallback(t *testing.T) {
	styles := map[string]screen.Style{
		"titleBarText": titleBarText, "labelBase": labelBase, "titleBase": titleBase, "bold21": bold21, "valueSmall": valueSmall,
	}
	// a hanzi, a Hangul syllable, Vietnamese a with breve and dot below, Arabic yeh initial form (Presentation Forms-B)
	for name, st := range styles {
		for _, r := range []rune{'\u6570', '\uD55C', '\u1EB7', '\uFEF3'} {
			if !st.Has(r) {
				t.Errorf("%s cannot draw U+%04X", name, r)
			}
		}
	}
}

// scripts is a model with names in Chinese, Japanese, Korean, Vietnamese, Arabic and with an emoji. The NEEDS YOU
// agent has a Chinese name and a Chinese command.
func scripts() agents.Model {
	at := func(m int) int64 { return now.Add(-time.Duration(m) * time.Minute).UnixNano() }
	return agents.Build([]agents.Agent{
		{Window: "w1", Name: "\u6570\u636E\u5E93\u5BA1\u67E5", State: "needs_input", BlockedBy: "approval",
			Message: "approve Bash: \u5220\u9664\u65E7\u8868", Cwd: "/work/\u6570\u636E", StateAt: at(4)},
		{Window: "w2", Name: "\u6570\u636E\u8FC1\u79FB agent", State: "working", Cwd: "/work/\u8FC1\u79FB", StateAt: at(1)},
		{Window: "w3", Name: "\u65E5\u672C\u8A9E\u306E\u30C6\u30B9\u30C8", State: "working", Cwd: "/work/\u30C6\u30B9\u30C8", StateAt: at(3)},
		{Window: "w4", Name: "\uD55C\uAD6D\uC5B4 \uAC80\uD1A0", State: "done", Cwd: "/work/\uAC80\uD1A0", StateAt: at(6)},
		{Window: "w5", Name: "\u0110\u1EB7ng review", State: "idle", Cwd: "/work/\u0110\u1EB7ng", StateAt: at(9)},
		{Window: "w6", Name: "\u0646\u0648\u0631 \u0627\u0644\u0647\u062F\u0649", State: "working", Cwd: "/work/\u0646\u0648\u0631", StateAt: at(12)},
		{Window: "w7", Name: "\U0001F98A fox review", State: "working", Cwd: "/work/fox", StateAt: at(15)},
	}, now)
}

func TestBoardScripts(t *testing.T) {
	c := screen.NewSize(800, 480, false)
	Paint(c, scripts(), now)
	golden.Check(t, c, "board-scripts-800x480.png")
}

func TestOverlayScripts(t *testing.T) {
	c := screen.NewSize(800, 480, false)
	Frame(c, scripts(), now, true, false)
	golden.Check(t, c, "overlay-scripts-800x480.png")
}
