# stillboard phase 1b: board text and the break-ui fixes Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** The board draws any pane name and agent message that tuios can send: every script through a fallback
pixel font, emoji as one pixel icon, real message forms parsed, and the break-ui fixes that real data or the
tuios contract triggers.

**Architecture:** `agents` drops the BLOCKED word and gains display labels and the fixed sort. `board` gets one
text layer (NFC, grapheme clusters, emoji icons, end and middle cuts, a 2-line wrap, a message parser) that every
data-derived text goes through. The fallback font comes from go-opendisplay `screen` (a release with font
fallback) and an embedded, subset OFL pixel font.

**Tech Stack:** Go 1.27.4, go-opendisplay `screen`, `golang.org/x/text/unicode/norm` (and `bidi` if Arabic stays),
`github.com/rivo/uniseg`, Unicode `emoji-data.txt` (generated table), fontTools (`uvx`) for coverage and subsetting.

**Spec:** `docs/superpowers/specs/2026-12-07-stillboard-design.md`. Inputs: the break-ui report and the person's
decisions (scratchpad `deep/findings.md`), the data report (`deep/data-report.md`), the font report (`deep/font-report.md`).

## Global Constraints

- Everything from phase 1: module `github.com/cr2007/stillboard`, `go 1.27.4`; canvas `screen.NewSize(w, h, false)`;
  positions from the canvas bounds; ASD-STE100 in comments and user-facing text; no em dashes, no emoji in code,
  comments, tests (use `\U0001F98A` escapes for emoji test data), commits or reports; builds through
  `~/.local/bin/capped`; signed Conventional Commits staged by exact path, no attribution; never `git stash`; no push.
- New dependencies allowed: `github.com/rivo/uniseg`, packages of `golang.org/x/text`. Nothing else.
- Real data rules (tuios source): name and message at most 256 bytes on the wire; hook messages at most 100 runes,
  one line, secrets already redacted by tuios; `blocked_by` is "approval", "question" or "", only on needs_input;
  `agent_state_at` is 0 when nothing set it (after a tuios restore); `limit_resets` is harness text, at most 48 bytes.
- Message forms (tuios internal/integration): "approve <Tool>: <detail>", "approve <tool>", "approve a tool call",
  "plan: <title>", a question text, free text, "Stopped on the usage limit.", "stopped on an error".
- The approved board look stays. New parts (emoji icon, fallback glyphs) match the pixel style.
- Dropped findings (not triggered by real data or a documented limit): 8 (3-digit tile labels), 9 (days),
  13 (future time), 14 (2 KB cap), 15 (folder "/").

## Review Focus

1. A tuios restore sets every `agent_state_at` to 0: no "499070h", no 1970 time in the title bar, the board still
   sorts and the overlay still opens. Tests in Task 1 and Task 3.
2. A name that is only CJK, only Arabic or only emoji: the row shows glyphs or an icon, never an empty name. Tests in Task 5.
3. A cut never splits a grapheme cluster (a letter from its mark, a ZWJ emoji). Fuzz in Task 2.
4. The real form "approve Edit: /long/path/to/file.go" shows the file name. Tests in Task 2 and Task 4.
5. A small panel (296 x 128) with an agent that needs you shows its name. Test in Task 4.

---

### Task 1: agents: no BLOCKED word, labels, sort, unknown time

**Files:** Modify `agents/agent.go`, `agents/model.go`, `agents/*_test.go`; minimal compile fixes in `board/board.go`
(tiles) and `icons/icons.go` (drop the Blocked case); `board/testdata/agents.json`, all goldens; the spec.

**Interfaces (produces):**
```go
const ( NeedsYou Word = iota; Done; Working; Idle )   // Blocked is gone
func WordOf(a Agent) Word                              // blocked_by no longer maps to a word
func StateWord(a Agent, loc *time.Location) string     // needs_input: "approval" | "question" | "needs you"
func (a Agent) Folder() string                         // last part of cwd (moved from board.Folder)
func (a Agent) ShortID() string                        // first 8 runes of Window, as tuios shows pane ids
type Model struct { Working, Active int; Counts [3]int /* NeedsYou, Done, Working */; Rows []Row;
                    Overlay *Agent; MoreNeedYou int; Last *Agent; /* unexported: dup names */ }
func (m Model) Label(a Agent) string                   // name; "" -> Folder, then ShortID; a repeated name -> "name ShortID"
```

- [ ] **Step 1: failing tests**
  - `TestWordOfIgnoresBlockedBy`: `{State: "working", BlockedBy: "approval"}` is Working.
  - `TestStateWordNeedsInput`: blocked_by "approval" gives "approval", "question" gives "question", "" gives "needs you".
  - `TestOrderNeedsInputFirst`: limit_reached 2h, errored 7m, needs_input 3m, needs_input 90s give rows needs 3m, needs 90s, limit 2h, errored 7m.
  - `TestUnknownTime`: a working agent with StateAt 0 sorts after a working agent at 5m; `Build` of agents that all have StateAt 0 gives `Last == nil`; a needs_input agent with StateAt 0 (not focused) is the overlay only when no agent with a known time passes the hold, and it counts in MoreNeedYou otherwise.
  - `TestLabel`: empty name with cwd "/work/x" gives "x"; empty name and empty cwd gives "6df48c29" for window "6df48c29-a41b-46ad-b4bc-d2025cc1d431"; two agents named "claude" give "claude 6df48c29" and "claude dfbecb9b"; a unique name gives the name.
  - `FuzzBuild` (seed from the fixture): no panic; `Counts[0]+Counts[1]+Counts[2] == Active`; the rows stand for every agent (`sum(1+More) == len(list)`).
- [ ] **Step 2: run, see them fail.** `~/.local/bin/capped go test ./agents/`
- [ ] **Step 3: implement.** Sort key: Word; inside NeedsYou, needs_input before the other states; known StateAt ascending; StateAt 0 after known; then Window. Overlay eligible: needs_input, not focused, and StateAt 0 or `now-StateAt >= Hold`; pick the smallest known StateAt, an unknown one only when no known one passes. `Last` skips StateAt 0.
- [ ] **Step 4: board and icons compile fixes.** Tiles: three columns NeedsYou, Done, Working (`screen.Columns(tiles, 3, screen.GapMedium)`). Drop the Blocked icon case. Keep `board.Folder` for now: Tasks 3 and 4 move the callers to `a.Folder()`, and the integration removes it.
- [ ] **Step 5: fixture and goldens.** In `board/testdata/agents.json`: remove `blocked_by` from "docs pass"; give "release prep" `blocked_by: "approval"` and the real message form `"approve Bash: git push origin release-1.2 --token=ghp_a1B2c3D4e5F6g7H8i9J0"`. Make all goldens again with `-update`; Read each; three tiles, rows as before.
- [ ] **Step 6: spec.** Update "State mapping" (no BLOCKED row; needs_input row word from blocked_by), "Board layout" (three tiles), "Icons" (no blocked icon), and add "Display label" rules.
- [ ] **Step 7: all tests, commit** `feat(agents): drop the BLOCKED tile, add labels and the needs-you sort`.

### Task 2: board text layer and message parser

**Files:** Modify `board/text.go`; create `board/emoji.go` (generated table), `board/message.go`, `icons/emoji.go`;
tests `board/text_test.go`, `board/message_test.go`, `icons/emoji_test.go`. Do not touch `board/board.go` or `board/overlay.go`.

**Interfaces (produces):**
```go
func Fit(st screen.Style, s string, w int) string        // NFC; cut by grapheme cluster; "..." at the end
func FitMiddle(st screen.Style, s string, w int) string  // keeps the start and the end, "..." in the middle
func Wrap2(st screen.Style, s string, w int) (l1, l2 string) // break at a space when it can; l2 cut with Fit
func textWidth(st screen.Style, s string) int            // an emoji cluster counts as the icon advance
func drawText(c *screen.Canvas, x, top int, st screen.Style, s string) int // text runs and emoji icons; returns the advance
func isEmoji(cluster string) bool
func parseMessage(msg, blockedBy string) (question, command string, path bool)
// icons
func Emoji(c *screen.Canvas, x, y, n int)                 // n x n smiling face: ring, two eyes, smile, board icon style
```
Emoji rule (UTS #51): a cluster is an emoji when its first rune is Extended_Pictographic and (it has
Emoji_Presentation, or the cluster holds U+FE0F or U+200D), or it is a regional-indicator pair, or a keycap
(base + U+FE0F + U+20E3). Generate `board/emoji.go` from Unicode `emoji-data.txt` (download it, put the URL and
version in the header comment; commit only the generated Go table). Icon: `n = max(8, st.Size*4/5)`, top at
`top + (st.LineHeight-n)/2`, advance `n+2`.

parseMessage (input already masked):
| Input | question | command | path |
|---|---|---|---|
| "" with blocked_by "approval" / "question" / "" | "Waits for your approval" / "Has a question for you" / "Waits for you" | "" | false |
| "approve Edit: /work/app/src/routes/settings/members/page.tsx" | "Approve Edit?" | the detail | true (one token with "/") |
| "approve Bash: git push origin main" | "Approve Bash?" | "git push origin main" | false |
| "approve a tool call" | "Approve a tool call?" | "" | false |
| "approve WebFetch" | "Approve WebFetch?" | "" | false |
| "plan: Split the board text layer" | "Approve the plan?" | "Split the board text layer" | false |
| "Line one\nline two\nline three" | "Line one" | "line two line three" | false |
| "Which database should I migrate first?" | the text | "" | false |

- [ ] **Step 1: failing tests**: every parseMessage row; `TestFitCluster` (`"Đặng review"` in NFD cut never leaves a lone mark; a ZWJ family emoji is kept whole or dropped whole); `TestFitMiddle` (`"/work/app/src/routes/settings/members/page.tsx"` at 200 px keeps "page.tsx" at the end and fits); `TestWrap2`; `TestIsEmoji` (U+1F98A yes; U+00A9 alone no; U+2764 U+FE0F yes; flag pair yes; "1" U+FE0F U+20E3 yes); `TestEmojiIcon` (ink only inside n x n); `FuzzFit`, `FuzzFitMiddle` (any string, w 0..600: `textWidth(out) <= w`, valid UTF-8, no split cluster); `FuzzMask` (`Mask("API_KEY="+tok)` holds no `"="+tok` for any non-empty tok of `[A-Za-z0-9_-]`).
- [ ] **Step 2: run, see them fail.**
- [ ] **Step 3: implement.** Existing TestFit, TestMask and the goldens must still pass unchanged.
- [ ] **Step 4: all tests, commit** `feat(board): add a text layer with clusters, emoji icons and a message parser`.

### Task 3: board rows and title bar use the text layer

**Files:** Modify `board/board.go`, `board/board_test.go`, goldens. Needs Tasks 1 and 2.
- Rows: the label is `m.Label(r.Agent)`; every data text (label, folder, state word, title bar) is drawn with `drawText` and cut with `Fit`.
- Limit (#7): when the state text does not fit, drop a trailing " (...)" first, then `Fit`. `TestStateText`: "limit until 11:10am (Australia/Sydney)" at 160 px gives "limit until 11:10am".
- Unknown time (#12): no age when StateAt is 0. `TestAgeText`: StateAt 0 gives "".
- The title bar uses `m.Label(*m.Last)`.
- [ ] Tests first, then code, then goldens with `-update` and Read; commit `fix(board): draw rows through the text layer`.

### Task 4: overlay uses the parser and the text layer

**Files:** Modify `board/overlay.go`, `board/overlay_test.go`, goldens. Needs Tasks 1 and 2.
- Body: `parseMessage(Mask(a.Message), a.BlockedBy)`. Command present: the command box; cut with `FitMiddle` when `path`, else `Fit`. No command: the question uses `Wrap2` over the command area (two ValueSmall lines).
- Head (#2): when the full label and the age do not fit next to "NEEDS YOU", drop the words "NEEDS YOU" (the icon stays) and give the label the room.
- Small panel (#2): when the box would be under 150 px high, draw a one-line box, 52 px high, centred: the icon and "<label> needs you <age>", cut to fit.
- Label: `m.Label`; pass the label in (change `Overlay(c, a, more, now)` to take `label string`).
- [ ] Tests: `TestOverlayNameFirst` (400 x 300, the fixture: the head shows the full "release prep"); `TestOverlayOneLine` (296 x 128: ink in the box row and the label drawn, by a text width check); goldens for "approve Edit: <long path>" and the empty-message case at 800 x 480. Commit `fix(board): parse real message forms in the overlay`.

### Task 5: fallback fonts on the board (after the go-opendisplay release)

**Files:** Create `fonts/fonts.go` (embed), `fonts/fallback-cjk.ttf`, `fonts/fallback-arabic.otf`, `fonts/OFL.txt`
(both licences), `fonts/README.md` (sources, versions, the exact pyftsubset commands); modify `board/` styles;
tests and script goldens. Inputs: `deep/font-report.md` (scratchpad) and the go-opendisplay release notes.

- Fonts (SIL OFL 1.1; ship the licence text): Fusion Pixel Font 12px proportional zh_hans TTF 2026.11.10 (the OTF
  does not load in x/image sfnt), subset to GB2312 + Big5 level-1 + JIS level-1 hanzi, kana, Hangul, Latin
  extended and Vietnamese (3,672,464 bytes); GNU Unifont 18.0.02 OTF subset to the 36 hanzi gaps, Greek, Cyrillic,
  Arabic and the Arabic presentation forms (88,388 bytes). Make the subsets with the commands in the font report.
- Fallback chain per style (Fusion first, then Unifont): TRMNL12 and TRMNL16 -> Fusion 12, Unifont 16;
  TRMNL21 and Inter 26 -> Fusion 24, Unifont 32; Inter 38 -> Fusion 36, Unifont 48. Behind TRMNL21 Bold the
  fallbacks use the 1 px fake bold of the release.
- Every data-text style in `board` gets its chain in one place (one helper, package-level styles).
- Tests: `TestCoverage` (every rune of a per-script corpus: a GB2312 sample, kana, Hangul, all Vietnamese NFC
  letters, Arabic letters and presentation forms, is drawable: `Style.Has` on each style); goldens per script at
  800 x 480: CJK, Vietnamese, emoji, Arabic (after Task 6), mixed. Read each.

### Task 6: Arabic letter joining and right-to-left order

**Files:** Create `board/shape.go`, the generated table `board/arabic.go`, `board/shape_test.go`; modify
`board/text.go` (textWidth and drawText call `shape`). Needs Task 2.

- `shape(s string) string`: right-to-left order with `golang.org/x/text/unicode/bidi` (paragraph direction from the
  first strong character), then Arabic joining into presentation forms (isolated, initial, medial, final) and
  the required lam-alef ligatures (U+FEF5..U+FEFC). No optional ligatures. Text with no RTL character comes back
  unchanged.
- Generate `board/arabic.go` from Unicode `ArabicShaping.txt` (joining types) and `UnicodeData.txt` (the
  `<isolated>`, `<initial>`, `<medial>`, `<final>` decompositions); the header names the URL and the version.
- Oracle: `hb-shape --features=-liga` on the full Unifont (it has no GSUB, so HarfBuzz uses its own fallback
  Arabic shaper; `-liga` turns off the optional ligatures, the lam-alef ligatures stay). Run it for a list of
  names (single words, mixed with Latin, with lam-alef), map its glyph names to code points, and store the
  expected output in `board/testdata/arabic-shape.txt` with the command that made it.
  `TestShapeMatchesHarfBuzz` compares. Note any optional ligature HarfBuzz adds that stillboard does not do.
- Fit stays logical: cut by cluster in logical order, then shape the result for measuring and drawing.

### Task 7: verification

- Run the break-ui harness on all states and sizes; Read every frame.
- Compare shaped text with `hb-shape` for any script stillboard shapes itself.
- Whole-branch review. Frames on the real display with the device lock (full refresh); the person photographs them.
