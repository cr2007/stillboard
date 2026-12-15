"""Write the pyftsubset unicode files for the fallback fonts (see ../README.md).

Usage, in fonts/subset: uv run python -I sets.py <fusion-pixel-12px-proportional-zh_hans.ttf>

han-union.txt: the hanzi of GB2312, Big5 level 1 and JIS X 0208 level 1 (9,237 code points).
fusion-gaps.txt: the code points of han-union.txt that the Fusion font has no glyph for.
hangul-common.txt: the 2,350 Hangul syllables of KS X 1001. The other 8,822 are rare in names.
"""

import sys
from pathlib import Path

from fontTools.ttLib import TTFont


def decode_set(codec, lead, trail):
    """Give the code points of the two-byte characters of codec with these lead and trail bytes."""
    out = set()
    for a in lead:
        for b in trail:
            try:
                s = bytes([a, b]).decode(codec)
            except UnicodeDecodeError:
                continue
            if len(s) == 1:
                out.add(ord(s))
    return out


# GB2312 rows 16 to 87 are the hanzi.
gb2312 = decode_set("gb2312", range(0xB0, 0xF8), range(0xA1, 0xFF))
# Big5 level 1 is A440 to C67E.
big5 = {c for c in decode_set("big5", range(0xA4, 0xC7), [*range(0x40, 0x7F), *range(0xA1, 0xFF)])
        if 0xA440 <= int.from_bytes(chr(c).encode("big5"), "big") <= 0xC67E}
# JIS X 0208 level 1 kanji are rows 16 to 47.
jis = decode_set("euc_jp", range(0xB0, 0xD0), range(0xA1, 0xFF))
assert (len(gb2312), len(big5), len(jis)) == (6763, 5401, 2965), (len(gb2312), len(big5), len(jis))
han = gb2312 | big5 | jis
# KS X 1001 rows 16 to 40 are the Hangul syllables.
hangul = decode_set("euc_kr", range(0xB0, 0xC9), range(0xA1, 0xFF))
assert len(hangul) == 2350, len(hangul)

here = Path(__file__).parent
cmap = set(TTFont(sys.argv[1], lazy=True).getBestCmap())
for name, s in [("han-union.txt", han), ("fusion-gaps.txt", han - cmap), ("hangul-common.txt", hangul)]:
    (here / name).write_text(",".join(f"U+{c:04X}" for c in sorted(s)))
    print(name, len(s))
