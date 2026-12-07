package board

import (
	"testing"
	"time"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
)

func TestStylesHaveFallback(t *testing.T) {
	styles := map[string]screen.Style{
		"titleBarText": titleBarText, "labelBase": labelBase, "titleBase": titleBase, "bold21": bold21, "valueSmall": valueSmall,
	}
	// a hanzi, a Hangul syllable, Vietnamese a with breve and dot below, Arabic yeh initial form (Presentation Forms-B)
	for name, st := range styles {
		for _, r := range []rune{'数', '한', 'ặ', 'ﻳ'} {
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
		{Window: "w1", Name: "数据库审查", State: "needs_input", BlockedBy: "approval",
			Message: "approve Bash: 删除旧表", Cwd: "/work/数据", StateAt: at(4)},
		{Window: "w2", Name: "数据迁移 agent", State: "working", Cwd: "/work/迁移", StateAt: at(1)},
		{Window: "w3", Name: "日本語のテスト", State: "working", Cwd: "/work/テスト", StateAt: at(3)},
		{Window: "w4", Name: "한국어 검토", State: "done", Cwd: "/work/검토", StateAt: at(6)},
		{Window: "w5", Name: "Đặng review", State: "idle", Cwd: "/work/Đặng", StateAt: at(9)},
		{Window: "w6", Name: "نور الهدى", State: "working", Cwd: "/work/نور", StateAt: at(12)},
		{Window: "w7", Name: "\U0001F98A fox review", State: "working", Cwd: "/work/fox", StateAt: at(15)},
	}, now)
}

func TestBoardScripts(t *testing.T) {
	c := screen.NewSize(800, 480, false)
	Paint(c, scripts(), now)
	golden(t, c, "board-scripts-800x480.png")
}

func TestOverlayScripts(t *testing.T) {
	c := screen.NewSize(800, 480, false)
	Frame(c, scripts(), now)
	golden(t, c, "overlay-scripts-800x480.png")
}
