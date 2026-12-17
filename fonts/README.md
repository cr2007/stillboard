# Fallback pixel fonts

Both files are subsets of OFL 1.1 fonts. Licence texts are in `LICENSES/`.
Neither font declares a Reserved Font Name.
The subsets drop GSUB, hinting and the vertical tables. The CJK subset keeps GPOS with the `kern` feature only.
The sfnt reader (x/image v0.48.0) reads GPOS PairPos kerning first, then the `kern` table.
Fusion has 11,420 kern pairs in the subset, each -1 px at 12 px. Unifont has no kerning.

## fallback-cjk.ttf

- Font: Fusion Pixel Font, 12px proportional, zh_hans, TrueType.
- Version: 2026.11.10.
- Source: https://github.com/TakWolf/fusion-pixel-font/releases/tag/2026.11.10
- Licence: SIL OFL 1.1, copyright (c) 2022 TakWolf. The zip also ships the Ark Pixel, Cubic 11 and Galmuri licences.
- Size: 2,307,728 bytes.
- Keeps: 9,237 hanzi (GB2312, Big5 level-1 and JIS X 0208 level-1, minus gaps in Fusion),
  the 2,350 common Hangul syllables (KS X 1001),
  U+0080-024F, U+1E00-1EFF, U+3000-30FF, U+3131-318E, U+FF00-FFEF.
- Leaves out the 8,822 rare Hangul syllables (1.37 MB). The board skips them in a name.
  A name with no other letters shows the folder of the pane.
- Use the TTF. The OTF does not load in x/image sfnt.

```sh
paste -sd, han-union.txt hangul-common.txt > cjk.txt
pyftsubset fusion-pixel-12px-proportional-zh_hans.ttf \
  --unicodes-file=cjk.txt \
  --unicodes=U+0080-024F,U+1E00-1EFF,U+3000-30FF,U+3131-318E,U+FF00-FFEF \
  --layout-features=kern --drop-tables+=GSUB,vhea,vmtx --no-hinting \
  '--name-IDs=*' '--name-languages=*' --output-file=../fallback-cjk.ttf
```

`subset/han-union.txt` is a comma-separated list of the 9,237 code points of the three hanzi sets.
`subset/hangul-common.txt` is the same for the 2,350 syllables.

## fallback-arabic.otf

- Font: GNU Unifont, OpenType CFF.
- Version: 18.0.02.
- Source: https://unifoundry.com/pub/unifont/unifont-18.0.02/font-builds/unifont-18.0.02.otf
- Licence: SIL OFL 1.1 (the font is dual-licensed with GPL 2 and the font embedding exception).
- Size: 88,388 bytes.
- Keeps: U+0370-04FF (Greek, Cyrillic), U+0600-06FF, U+FB50-FDFF, U+FE70-FEFF (Arabic and forms),
  and the 36 GB2312 hanzi that Fusion does not have.

```sh
pyftsubset unifont-18.0.02.otf \
  --unicodes-file=fusion-gaps.txt \
  --unicodes=U+0370-04FF,U+0600-06FF,U+FB50-FDFF,U+FE70-FEFF \
  --layout-features= --drop-tables+=GSUB,GPOS,vhea,vmtx --no-hinting \
  '--name-IDs=*' '--name-languages=*' --output-file=../fallback-arabic.otf
```

`subset/fusion-gaps.txt` is `han-union.txt` minus the Fusion cmap (36 code points).

## Inter (the app window)

`frontend/public/fonts/Inter.ttf` is a Latin subset of Inter 4.001 (877 KB before, 167 KB now), with both axes.
Other scripts in the window use the system font.

```sh
pyftsubset Inter.ttf \
  --unicodes=U+0020-007E,U+00A0-017F,U+0218-021B,U+2000-2026,U+202F,U+2030,U+2039-203A,U+20A0-20C0,U+2122,U+2190-2193,U+2212 \
  --layout-features=kern,tnum,ccmp,locl,mark,mkmk,calt --output-file=Inter-latin.ttf
```

## Sources

`subset/sets.py` makes `han-union.txt`, `fusion-gaps.txt` and `hangul-common.txt` from the Python codecs and the Fusion TTF.
Run it in `subset/` (a uv project): `uv run python -I sets.py fusion-pixel-12px-proportional-zh_hans.ttf`.
Run the two pyftsubset commands in `subset/` with `uvx --from fonttools pyftsubset`.
