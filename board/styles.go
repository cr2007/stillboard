package board

import (
	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/fonts"
)

// The fallback pixel fonts. They are embedded and their tests parse them, so a parse error is a build fault.
var fusion, unifont = mustFont(fonts.CJK), mustFont(fonts.Arabic)

// mustFont parses the font b, or panics.
func mustFont(b []byte) *screen.Font {
	f, err := screen.NewFont(b)
	if err != nil {
		panic(err)
	}
	return f
}

// withFallback gives st with Fusion at fusionSize, then Unifont at unifontSize, for the runes st has no glyph for.
// The sizes are whole multiples of the design size (Fusion 12, Unifont 16), so the glyphs stay crisp.
func withFallback(st screen.Style, fusionSize, unifontSize int) screen.Style {
	// only behind TRMNL21 Bold: at 12 px a 1 px fake bold fills the counters of complex hanzi
	bold := st.Font == screen.TRMNL21Bold
	st.Fallback = []screen.Style{
		{Font: fusion, Size: fusionSize, LineHeight: st.LineHeight, FakeBold: bold},
		{Font: unifont, Size: unifontSize, LineHeight: st.LineHeight, FakeBold: bold},
	}
	return st
}

// The styles that draw data text (names, folders, states, messages). Fixed English text and the top line keep the
// plain screen styles.
var (
	titleBarText = withFallback(screen.TitleBarText, 12, 16) // TRMNL16 Bold
	labelBase    = withFallback(screen.LabelBase, 12, 16)    // TRMNL16 Bold
	titleBase    = withFallback(screen.TitleBase, 24, 32)    // TRMNL21
	bold21       = withFallback(screen.Style{Font: screen.TRMNL21Bold, Size: 21, LineHeight: 21}, 24, 32)
	valueSmall   = withFallback(screen.ValueSmall, 24, 32) // Inter 26
)
