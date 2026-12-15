package fonts

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

// parse parses a font or stops the test.
func parse(t *testing.T, name string, data []byte) *sfnt.Font {
	t.Helper()
	f, err := sfnt.Parse(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return f
}

// rng gives the runes from lo to hi that keep accepts (all of them when keep is nil).
func rng(lo, hi rune, keep func(rune) bool) []rune {
	var out []rune
	for r := lo; r <= hi; r++ {
		if keep == nil || keep(r) {
			out = append(out, r)
		}
	}
	return out
}

// vietnamese returns the NFC letters of Vietnamese that sit in the Latin blocks.
func vietnamese() []rune {
	seen := map[rune]bool{}
	var out []rune
	tones := []rune{0, 0x300, 0x301, 0x309, 0x303, 0x323}
	for _, base := range "aăâeêioôơuưyAĂÂEÊIOÔƠUƯYđĐ" {
		for _, tone := range tones {
			s := norm.NFC.String(string(base) + string(tone))
			if tone == 0 {
				s = string(base)
			}
			rs := []rune(s)
			if len(rs) != 1 {
				continue
			}
			r := rs[0]
			if r >= 0x80 && !seen[r] && (r >= 0xC0 && r <= 0x1B0 || r >= 0x1EA0 && r <= 0x1EF9) {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	return out
}

func TestCoverage(t *testing.T) {
	cjk, ar := parse(t, "CJK", CJK), parse(t, "Arabic", Arabic)
	var b sfnt.Buffer
	has := func(f *sfnt.Font, r rune) bool {
		g, err := f.GlyphIndex(&b, r)
		return err == nil && g != 0
	}
	hanzi := []rune("数据迁移你好世界中国人大小上下日月水火山木金土电话时间工作系统服务错误文件目录网络开始结束运行代码测")
	if len(hanzi) != 50 {
		t.Fatalf("hanzi sample has %d runes, want 50", len(hanzi))
	}
	gaps := readSet(t, "fusion-gaps.txt")
	if len(gaps) != 36 {
		t.Fatalf("gap list has %d runes, want 36", len(gaps))
	}
	corpus := []struct {
		name  string
		runes []rune
		font  *sfnt.Font // the font that must hold every rune
	}{
		{"hiragana", rng(0x3041, 0x3096, nil), cjk},
		{"katakana", rng(0x30A1, 0x30FA, nil), cjk},
		{"hangul", readSet(t, "hangul-common.txt"), cjk},
		{"vietnamese", vietnamese(), cjk},
		{"hanzi", hanzi, cjk},
		{"arabic", rng(0x0621, 0x064A, nil), ar},
		{"arabic-forms-b", rng(0xFE70, 0xFEFC, unicode.IsLetter), ar},
		{"greek", rng(0x0391, 0x03C9, unicode.IsLetter), ar},
		{"cyrillic", rng(0x0410, 0x044F, nil), ar},
		{"gap-hanzi", gaps, ar},
	}
	for _, c := range corpus {
		for _, r := range c.runes {
			if !has(c.font, r) {
				t.Errorf("%s: U+%04X is missing from its font", c.name, r)
			}
		}
	}
	for _, r := range gaps {
		if has(cjk, r) {
			t.Errorf("gap hanzi U+%04X is in Fusion, so it is not a gap", r)
		}
	}
}

// readSet reads the code points of a list in subset/.
func readSet(t *testing.T, name string) []rune {
	t.Helper()
	data, err := os.ReadFile("subset/" + name)
	if err != nil {
		t.Fatal(err)
	}
	var out []rune
	for _, f := range strings.Split(strings.TrimSpace(string(data)), ",") {
		n, err := strconv.ParseInt(strings.TrimPrefix(f, "U+"), 16, 32)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, rune(n))
	}
	return out
}

func TestFusionKerning(t *testing.T) {
	f := parse(t, "CJK", CJK)
	var b sfnt.Buffer
	const ppem = 12
	ppemFx := fixed.I(ppem)
	g0, _ := f.GlyphIndex(&b, 0xC0)
	g1, _ := f.GlyphIndex(&b, 0xDD)
	a0, err := f.GlyphAdvance(&b, g0, ppemFx, font.HintingNone)
	if err != nil {
		t.Fatal(err)
	}
	a1, err := f.GlyphAdvance(&b, g1, ppemFx, font.HintingNone)
	if err != nil {
		t.Fatal(err)
	}
	k, err := f.Kern(&b, g0, g1, ppemFx, font.HintingNone)
	if err != nil {
		t.Fatal(err)
	}
	if k != -fixed.I(1) {
		t.Errorf("kern U+00C0 U+00DD = %v, want -1 px", k)
	}
	if got, want := a0+a1+k, a0+a1-fixed.I(1); got != want {
		t.Errorf("pair width %v, want %v", got, want)
	}
}
