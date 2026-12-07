package fonts

import (
	"fmt"
	"testing"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

func parse(t *testing.T, name string, data []byte) *sfnt.Font {
	t.Helper()
	f, err := sfnt.Parse(data)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	return f
}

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
	corpus := []struct {
		name  string
		runes []rune
	}{
		{"hiragana", rng(0x3041, 0x3096, nil)},
		{"katakana", rng(0x30A1, 0x30FA, nil)},
		{"hangul", rng(0xAC00, 0xD7A3, nil)},
		{"vietnamese", vietnamese()},
		{"arabic", rng(0x0621, 0x064A, nil)},
		{"arabic-forms-b", rng(0xFE70, 0xFEFC, unicode.IsLetter)},
		{"hanzi", []rune("数据迁移你好世界中国人大小上下日月水火山木金土电话时间工作系统服务错误文件目录网络开始结束运行代码测")},
	}
	for _, c := range corpus {
		var nCJK, nAr, miss int
		for _, r := range c.runes {
			inC, inA := has(cjk, r), has(ar, r)
			if inC {
				nCJK++
			}
			if inA {
				nAr++
			}
			if !inC && !inA {
				miss++
				t.Errorf("%s: %s has no glyph", c.name, fmt.Sprintf("U+%04X", r))
			}
		}
		t.Logf("%s: %d runes, CJK font %d, Arabic font %d, missing %d", c.name, len(c.runes), nCJK, nAr, miss)
	}
	if n := len(corpus[6].runes); n != 50 {
		t.Errorf("hanzi sample has %d runes, want 50", n)
	}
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
