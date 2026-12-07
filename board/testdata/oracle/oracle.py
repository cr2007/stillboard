"""Build board/testdata/arabic-shape.txt from hb-shape (HarfBuzz) and check it against fribidi.

Needs hb-shape (HarfBuzz 15.2.0) and fribidi (GNU FriBidi 1.0.18) on the PATH, and the full Unifont OTF
https://unifoundry.com/pub/unifont/unifont-18.0.02/font-builds/unifont-18.0.02.otf in a new folder <dir>.
Usage, in board/testdata/oracle (a uv project): uv run python -I oracle.py <dir>/unifont-18.0.02.otf ../arabic-shape.txt
"""

import shutil
import subprocess
import sys
import unicodedata

from fontTools.ttLib import TTFont

HB = shutil.which("hb-shape") or sys.exit("hb-shape is not on the PATH")
FB = shutil.which("fribidi") or sys.exit("fribidi is not on the PATH")

NAMES = [
    "سلام",
    "الله",
    "نور الهدى",
    "نور الهدى agent",
    "agent علي 2",
    "مشروع 2",
    "خادم ٣",
    "الإعدادات",
    "محمّد",
    "تقرير (2)",
    "chat الآن",
    "الأمر",
    "agent علي 1.5",
    "agent علي 10:30",
    "agent علي 1,000",
    "agent علي 1/2",
    "ماء",
]

font_path, out_path = sys.argv[1], sys.argv[2]
font = TTFont(font_path)
gid2cp = {}
for cp, name in sorted(font.getBestCmap().items()):
    gid = font.getGlyphID(name)
    if gid in gid2cp and (0x600 <= cp <= 0x6FF or 0xFB50 <= cp <= 0xFEFF):
        print(f"warn: gid {gid} is U+{gid2cp[gid]:04X} and U+{cp:04X}", file=sys.stderr)
    gid2cp.setdefault(gid, cp)


def hb(text, direction, features):
    out = subprocess.run(
        [HB, f"--features={features}", "--no-positions", f"--direction={direction}", font_path, text],
        check=True, capture_output=True, text=True,
    ).stdout.strip()
    glyphs = []
    for g in out.strip("[]").split("|"):
        name, cl = g.split("=")
        glyphs.append((gid2cp[int(name.removeprefix("gid"))], int(cl)))
    return glyphs


def optional_liga(cp):
    d = unicodedata.decomposition(chr(cp)).split()
    return len(d) > 2 and d[0] in ("<isolated>", "<final>", "<initial>", "<medial>") and not 0xFEF5 <= cp <= 0xFEFC


def shape_run(text, direction, notes):
    cmd = f'hb-shape --features=-liga --no-positions --direction={direction} unifont-18.0.02.otf "{text}"'
    g = hb(text, direction, "-liga")
    if not any(optional_liga(cp) for cp, _ in g):
        return [cp for cp, _ in g], [cmd]
    plain = hb(text, direction, "-liga,-rlig")
    starts = sorted({cl for _, cl in g}) + [len(text)]
    out = []
    for cp, cl in g:
        if not optional_liga(cp):
            out.append(cp)
            continue
        end = starts[starts.index(cl) + 1]
        parts = [p for p, pc in plain if cl <= pc < end]
        notes.append(f"HarfBuzz makes the optional ligature U+{cp:04X}; stillboard draws "
                     + " ".join(f"U+{p:04X}" for p in parts) + " (from --features=-liga,-rlig).")
        out += parts
    return out, [cmd, cmd.replace("-liga", "-liga,-rlig")]


lines = [
    "# Arabic shaping oracle for TestShapeMatchesHarfBuzz (board/shape_test.go).",
    "# Font: GNU Unifont 18.0.02 OTF. Tools: HarfBuzz 15.2.0 hb-shape, GNU FriBidi 1.0.18.",
    "# Unifont has no Arabic GSUB, so hb-shape uses the HarfBuzz fallback Arabic shaper.",
    "# Method: `fribidi --levels --novisual` gives the bidi level of each character (logical order).",
    "# Each run of one level goes through the hb-shape command on its comment line (rtl for odd levels).",
    "# The runs go in visual order (UAX #9 rule L2). Glyph IDs map to code points through the font cmap.",
    "# HarfBuzz keeps a mark before its base in visual order; Unifont draws Arabic marks to the right of the pen.",
    "# Check: `fribidi --nopad` gives the same code points for each line, after its U+FEFF fillers are removed.",
    "# Format: input<TAB>expected code points in visual order.",
]
for name in NAMES:
    levels = [int(x) for x in subprocess.run(
        [FB, "--levels", "--novisual"], input=name + "\n", check=True, capture_output=True, text=True,
    ).stdout.split()]
    assert len(levels) == len(name), (name, levels)
    runs = []
    for ch, lv in zip(name, levels):
        if runs and runs[-1][0] == lv:
            runs[-1][1] += ch
        else:
            runs.append([lv, ch])
    notes, cmds, shaped = [], [], []
    for lv, text in runs:
        cps, c = shape_run(text, "rtl" if lv % 2 else "ltr", notes)
        cmds += c
        shaped.append((lv, cps))
    for top in range(max(levels), 0, -1):
        i = 0
        while i < len(shaped):
            if shaped[i][0] < top:
                i += 1
                continue
            j = i
            while j < len(shaped) and shaped[j][0] >= top:
                j += 1
            shaped[i:j] = shaped[i:j][::-1]
            i = j
    want = [cp for _, cps in shaped for cp in cps]
    fb = subprocess.run([FB, "--nopad"], input=name + "\n", check=True, capture_output=True, text=True).stdout
    fb = [ord(c) for c in fb.rstrip("\n") if c != "﻿"]
    if fb != want:
        print(f"fribidi differs for {name}: {' '.join(f'{c:04X}' for c in fb)}", file=sys.stderr)
        notes.append("FriBidi gives " + " ".join(f"U+{c:04X}" for c in fb) + ".")
    lines.append("")
    lines += ["# " + c for c in cmds] + ["# " + n for n in notes]
    lines.append(name + "\t" + " ".join(f"{cp:04X}" for cp in want))

with open(out_path, "w", encoding="utf-8") as f:
    f.write("\n".join(lines) + "\n")
