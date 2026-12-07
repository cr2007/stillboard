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
- Size: 3,680,356 bytes.
- Keeps: 9,237 hanzi (GB2312, Big5 level-1 and JIS X 0208 level-1, minus gaps in Fusion),
  U+0080-024F, U+1E00-1EFF, U+3000-30FF, U+3131-318E, U+AC00-D7A3, U+FF00-FFEF.
- Use the TTF. The OTF does not load in x/image sfnt.

```sh
pyftsubset fusion-pixel-12px-proportional-zh_hans.ttf \
  --unicodes-file=han-union.txt \
  --unicodes=U+0080-024F,U+1E00-1EFF,U+3000-30FF,U+3131-318E,U+AC00-D7A3,U+FF00-FFEF \
  --layout-features=kern --drop-tables+=GSUB,vhea,vmtx --no-hinting \
  '--name-IDs=*' '--name-languages=*' --output-file=../fallback-cjk.ttf
```

`subset/han-union.txt` is a comma-separated list of the 9,237 code points of the three hanzi sets.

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

## Sources

`subset/sets.py` makes `han-union.txt` and `fusion-gaps.txt` from the Python codecs and the Fusion TTF.
Run it in `subset/` (a uv project): `uv run python -I sets.py fusion-pixel-12px-proportional-zh_hans.ttf`.
Run the two pyftsubset commands in `subset/` with `uvx --from fonttools pyftsubset`.
