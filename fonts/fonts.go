// Package fonts holds two fallback pixel fonts for text that the board fonts cannot draw.
// CJK is Fusion Pixel 12px proportional (zh_hans). It covers Chinese, Japanese and Korean
// text, Vietnamese, and Latin extended letters.
// Arabic is GNU Unifont. It covers Arabic and its presentation forms, Greek, Cyrillic,
// and 36 rare hanzi that Fusion does not have.
// Both fonts are subsets under the SIL OFL 1.1. See README.md and LICENSES/.
package fonts

import _ "embed"

// CJK is the Fusion Pixel 12px subset in TrueType form.
//
//go:embed fallback-cjk.ttf
var CJK []byte

// Arabic is the Unifont subset in OpenType CFF form.
//
//go:embed fallback-arabic.otf
var Arabic []byte
