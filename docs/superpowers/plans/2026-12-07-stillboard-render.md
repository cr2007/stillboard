# stillboard phase 1: `stillboard render` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** `stillboard render -o FILE.png [-w W -h H]` reads the agents from tuios once and writes the agent
board (and the NEEDS YOU overlay when it applies) as a 1-bit PNG at any size.

**Architecture:** Package `agents` reads the tuios control socket and turns the agent list into a
board model (words, counts, tree rows, overlay pick). Package `icons` draws the state icons. Package
`board` paints the model on a `screen` canvas. `cmd/stillboard` joins them. No device in this phase.

**Tech Stack:** Go 1.27.4, `github.com/cr2007/go-opendisplay` v0.5.0 (package `screen` only), standard library.

**Spec:** `docs/superpowers/specs/2026-12-07-stillboard-design.md` (sections Data flow, State mapping,
Board layout, Icons, NEEDS YOU overlay, Display size, Tests). Reference frames: `docs/design/board.png`,
`docs/design/overlay.png`.

**Later plans:** phase 2 (`run`) waits for the go-opendisplay release with the 4 library helpers.
Phases 3 (`app`) and 4 (release builds) come after phase 2. Each gets its own plan.

## Global Constraints

- Module `github.com/cr2007/stillboard`, `go 1.27.4`. Only dependency: `github.com/cr2007/go-opendisplay v0.5.0`.
- Canvas: `screen.NewSize(w, h, false)`. Ink pixel: `c.SetColorIndex(x, y, 1)`. Paper: `0`.
- Small text in TRMNL pixel fonts. Inter only at 26 px and larger (`screen.ValueSmall`, `screen.ValueBase`).
- Never a full path on the board: only the last part of the folder name.
- All positions come from the canvas bounds. Nothing assumes 800 x 480.
- User-facing text, comments and commit messages: ASD-STE100. No em dashes. No emoji.
- Run every build and test through `~/.local/bin/capped`, for example `~/.local/bin/capped go test ./...`.
- Commits: signed Conventional Commits. Stage new files by exact path. Commit with
  `git commit -m "..." -- <paths>`. No attribution lines. After each commit, check `git log -1 --format=%B`.
  Never `git add -A`, never `git stash`, never push.
- Do not use the display. Phase 1 makes PNG files only.

## Review Focus

1. No agents, or only idle agents: the board says "No agents working", tiles show 0, no crash. Test in Task 6.
2. Long names, folders and messages: text is cut with "..." and never runs into the next column or out
   of the overlay box. Tests in Tasks 4 and 6 (the fixture has a long name and folder).
3. Small panels (296 x 128, 400 x 300): no panic, blocks that do not fit are left out. Tests in Tasks 6 and 7.
4. tuios not running, or an error reply: `render` exits 1 with a clear message, not a panic. Tests in Tasks 3 and 8.
5. A secret in the question or command: shown as `***`. Tests in Task 4, and the overlay fixture has a token.

---

### Task 1: Module, agent type and state words

**Files:**
- Create: `go.mod`, `go.sum`, `agents/agent.go`
- Test: `agents/agent_test.go`

**Interfaces:**
- Produces:
  ```go
  type Ref struct { Session string `json:"session"`; Window string `json:"window"` }
  type Agent struct {
      Window         string `json:"window_id"`
      Name           string `json:"name"`
      State          string `json:"state"`
      StateAt        int64  `json:"agent_state_at"` // Unix nanoseconds
      Cwd            string `json:"cwd"`
      Message        string `json:"message"`
      BlockedBy      string `json:"blocked_by"`
      FinishedUnread bool   `json:"finished_unread"`
      Focused        bool   `json:"focused"`
      LimitResets    string `json:"limit_resets"`
      Subagents      int    `json:"subagents"`
      Root           *Ref   `json:"root"`
  }
  type Word int
  const ( NeedsYou Word = iota; Blocked; Done; Working; Idle )
  func (w Word) String() string            // "needs you", "blocked", "done", "working", "idle"
  func WordOf(a Agent) Word
  func StateWord(a Agent, loc *time.Location) string
  ```

- [ ] **Step 1: Make the module**

Run: `go mod init github.com/cr2007/stillboard && go get github.com/cr2007/go-opendisplay@v0.5.0`
Expected: `go.mod` has `go 1.27.4` and requires `github.com/cr2007/go-opendisplay v0.5.0`.

- [ ] **Step 2: Write the failing tests**

```go
func TestWordOf(t *testing.T) {
	cases := []struct{ a Agent; want Word }{
		{Agent{State: "needs_input"}, NeedsYou},
		{Agent{State: "errored"}, NeedsYou},
		{Agent{State: "limit_reached"}, NeedsYou},
		{Agent{State: "needs_input", BlockedBy: "w1"}, NeedsYou},
		{Agent{State: "working", BlockedBy: "w1"}, Blocked},
		{Agent{State: "done", FinishedUnread: true}, Done},
		{Agent{State: "done"}, Idle},
		{Agent{State: "working"}, Working},
		{Agent{State: "idle"}, Idle},
		{Agent{State: "none"}, Idle},
		{Agent{State: "unknown"}, Idle},
		{Agent{State: "a-new-state"}, Idle},
	}
	for _, c := range cases {
		if got := WordOf(c.a); got != c.want {
			t.Errorf("WordOf(%+v) = %v, want %v", c.a, got, c.want)
		}
	}
}

func TestStateWord(t *testing.T) {
	cases := map[string]Agent{
		"needs you":         {State: "needs_input"},
		"error":             {State: "errored"},
		"limit until 15:00": {State: "limit_reached", LimitResets: "2026-12-07T15:00:00Z"},
		"limit until in 2h": {State: "limit_reached", LimitResets: "in 2h"},
		"limit":             {State: "limit_reached"},
		"blocked":           {State: "working", BlockedBy: "w1"},
		"done":              {State: "done", FinishedUnread: true},
		"idle":              {State: "none"},
	}
	for want, a := range cases {
		if got := StateWord(a, time.UTC); got != want {
			t.Errorf("StateWord(%+v) = %q, want %q", a, got, want)
		}
	}
}
```

- [ ] **Step 3: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./agents/`
Expected: FAIL, `undefined: Agent`.

- [ ] **Step 4: Implement `agents/agent.go`**

`WordOf` checks in this order: NEEDS YOU states, `BlockedBy != ""`, `done` with `FinishedUnread`,
`working`, else `Idle`. `StateWord` returns `WordOf(a).String()`, except `errored` gives "error" and
`limit_reached` gives "limit until HH:MM" (RFC 3339 parsed, shown in `loc`), "limit until <raw>" when it
does not parse, and "limit" when empty.

- [ ] **Step 5: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./agents/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add go.mod go.sum agents/agent.go agents/agent_test.go
git commit -m "feat(agents): add the tuios agent type and the state words" -- go.mod go.sum agents/agent.go agents/agent_test.go
```

### Task 2: Board model

**Files:**
- Create: `agents/model.go`
- Test: `agents/model_test.go`

**Interfaces:**
- Consumes: `Agent`, `Word`, `WordOf` (Task 1).
- Produces:
  ```go
  const Hold = 20 * time.Second
  type Row struct {
      Agent Agent
      Word  Word
      Child bool // drawn under its lead with a tree line
      More  int  // collapsed row: the number of other children it stands for
  }
  type Model struct {
      Working, Active int    // "N of M agents working": Working = WORKING, Active = all not idle
      Counts          [4]int // index NeedsYou, Blocked, Done, Working
      Rows            []Row  // in draw order
      Overlay         *Agent // the needs_input agent to show, nil for none
      MoreNeedYou     int    // other agents that pass the overlay rule
      Last            *Agent // the agent with the newest StateAt, nil when the list is empty
  }
  func Build(list []Agent, now time.Time) Model
  ```

- [ ] **Step 1: Write the failing tests**

Use a helper `ag(win, name, state string, age time.Duration) Agent` that sets `StateAt = now.Add(-age).UnixNano()`,
with `now = time.Date(2026, 12, 7, 14, 32, 0, 0, time.UTC)`. Set other fields on the returned value.

```go
func TestCounts(t *testing.T)        // needs_input, errored, working, working+BlockedBy, done+unread, done, idle
                                     // -> Counts == [4]int{2, 1, 1, 1}, Working == 1, Active == 5
func TestOrder(t *testing.T)         // a working 18m, b working 2m, c needs_input 4m, d idle 1h, e done+unread 5m
                                     // -> row names: c, e, a, b, d
func TestTreeShowsTwoChildren(t *testing.T)
                                     // lead L working 10m; C1 working+BlockedBy 1m and C2 working 3m with Root{Window: L}
                                     // plus a lone W working 30m
                                     // -> rows L, C1 (Child), C2 (Child), W: the tree sorts by its most urgent member
func TestTreeCollapsesThreeOrMore(t *testing.T)
                                     // lead with 4 children: working 1m, done+unread 2m, working 3m, idle 4m
                                     // -> 2 rows: lead, then the done child with Child == true and More == 3
                                     // -> Counts still count all 5 agents
func TestOrphanChildIsTopLevel(t *testing.T)
                                     // Root.Window names a window not in the list -> Child == false
func TestOverlayPick(t *testing.T)   // A needs_input 30s, B needs_input 5m, C needs_input 10s (under Hold),
                                     // D needs_input 2m Focused, E errored 10m, F needs_input with StateAt 1m in the future
                                     // -> Overlay.Name == "B", MoreNeedYou == 1
func TestOverlayNoneForErrorAndLimit(t *testing.T)
                                     // errored and limit_reached only -> Overlay == nil
func TestLast(t *testing.T)          // Last is the agent with the newest StateAt; Build(nil, now).Last == nil
```

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./agents/`
Expected: FAIL, `undefined: Build`.

- [ ] **Step 3: Implement `Build` in `agents/model.go`**

Tree and order rules (the tests do not fix all of them):
1. An agent is a child when `Root != nil`, `Root.Window != a.Window`, and an agent with that window is in
   the list. All deeper levels sit flat under the root lead. Other agents are leads.
2. Sort key of one agent: `(Word, StateAt ascending, Window)`. Smaller `StateAt` is longer in that state.
3. Sort key of a tree: the smallest member key. The lead stays first in its tree.
4. Children in key order. 1 or 2 children: one row each. 3 or more: one row with the first child and
   `More = len(children) - 1`.
5. Overlay rule: `State == "needs_input"`, `!Focused`, `now - StateAt >= Hold`. Pick the smallest `StateAt`.
   `MoreNeedYou` counts the other agents that pass.

Use `sort.SliceStable`.

- [ ] **Step 4: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./agents/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add agents/model.go agents/model_test.go
git commit -m "feat(agents): build the board model with trees, counts and the overlay pick" -- agents/model.go agents/model_test.go
```

### Task 3: tuios socket client

**Files:**
- Create: `agents/client.go`
- Test: `agents/client_test.go`

**Interfaces:**
- Consumes: `Agent` (Task 1).
- Produces:
  ```go
  func SocketPath() string
  func List(ctx context.Context, path string) ([]Agent, error)
  ```

Protocol (tuios control protocol version 1): one JSON line per request, one JSON line per reply.
Request: `{"id":1,"verb":"list-agents","params":{"all_sessions":true}}`.
Reply: `{"id":1,"result":{"type":"agent_list","agents":[...]}}` or
`{"id":1,"error":{"code":"...","message":"...","hint":{...}}}`.

- [ ] **Step 1: Write the failing tests**

```go
func TestListReply(t *testing.T)    // fake server on filepath.Join(t.TempDir(), "s.sock") reads one line,
                                    // checks verb == "list-agents" and params.all_sessions == true,
                                    // replies with 2 agents (one with root.window set)
                                    // -> len 2, names match, agents[1].Root.Window matches
func TestListError(t *testing.T)    // server replies {"id":1,"error":{"code":"bad_param","message":"no such param"}}
                                    // -> err != nil, strings.Contains(err.Error(), "bad_param")
func TestListNoDaemon(t *testing.T) // path to a socket that does not exist
                                    // -> strings.Contains(err.Error(), "tuios is not running")
func TestSocketPath(t *testing.T)   // t.Setenv("TUIOS_SOCKET", "/x/s.sock") -> "/x/s.sock"
                                    // t.Setenv("TUIOS_SOCKET", ""); t.Setenv("XDG_RUNTIME_DIR", "/r") -> "/r/tuios/tuios.sock"
```

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./agents/`
Expected: FAIL, `undefined: List`.

- [ ] **Step 3: Implement `agents/client.go`**

`SocketPath`: `$TUIOS_SOCKET`, else `$XDG_RUNTIME_DIR/tuios/tuios.sock`, else
`/run/user/<uid>/tuios/tuios.sock` when `/run/user/<uid>` exists, else `/tmp/tuios-<uid>/tuios.sock`.
`List`: dial `unix` with the context; 5 s deadline when the context has none; read one line with
`bufio.Reader.ReadBytes('\n')` (a reply can be large). A dial error gives
`fmt.Errorf("tuios is not running at %s: %w", path, err)`. An error reply gives
`fmt.Errorf("tuios %s: %s", code, message)`.

- [ ] **Step 4: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./agents/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add agents/client.go agents/client_test.go
git commit -m "feat(agents): read the agent list from the tuios socket" -- agents/client.go agents/client_test.go
```

### Task 4: Text helpers

**Files:**
- Create: `board/text.go`
- Test: `board/text_test.go`

**Interfaces:**
- Produces:
  ```go
  func Coarse(d time.Duration) string
  func Fit(st screen.Style, s string, w int) string
  func Folder(cwd string) string
  func Mask(s string) string
  ```

- [ ] **Step 1: Write the failing tests**

```go
func TestCoarse(t *testing.T) {
	cases := map[time.Duration]string{
		-time.Minute: "1m", 0: "1m", 59 * time.Second: "1m", 4 * time.Minute: "4m",
		59*time.Minute + 59*time.Second: "59m", time.Hour: "1h", 150 * time.Minute: "2h", 26 * time.Hour: "26h",
	}
	// each Coarse(d) == want
}

func TestFit(t *testing.T) {
	st := screen.LabelBase
	long := strings.Repeat("folder-name-", 10)
	got := Fit(st, long, 100)
	// st.Width(got) <= 100 && strings.HasSuffix(got, "...")
	// Fit(st, "ok", 100) == "ok"
	// Fit(st, long, 5) == ""
}

func TestFolder(t *testing.T) {
	// "/work/webshop" -> "webshop", "/work/webshop/" -> "webshop", `C:\work\shop` -> "shop", "" -> "", "/" -> ""
}

func TestMask(t *testing.T) {
	cases := map[string]string{
		"export API_KEY=abc123 && run":               "export API_KEY=*** && run",
		"deploy --password=hunter2":                  "deploy --password=***",
		"GITHUB_TOKEN=x9 gh pr list":                 "GITHUB_TOKEN=*** gh pr list",
		"curl -H 'Authorization: Bearer xyz' url":    "curl -H 'Authorization: ***' url",
		"push --token ghp_a1B2c3D4e5F6g7H8i9J0k":     "push --token ***",
		"git push origin release-1.2":                "git push origin release-1.2",
		"cd some_long_folder_name_without_digits":    "cd some_long_folder_name_without_digits",
	}
	// each Mask(in) == want
}
```

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./board/`
Expected: FAIL, `undefined: Coarse`.

- [ ] **Step 3: Implement `board/text.go`**

`Fit` cuts runes from the end until `st.Width(s + "...") <= w`. `Folder` trims trailing `/` and `\`, then
takes the part after the last `/` or `\`. `Mask` applies, in order:
1. `(?i)([A-Za-z0-9_-]*(?:key|token|secret|password))=\S+` to `${1}=***`
2. `(?i)(authorization:\s*)[^\s'"]+(?:\s+[^\s'"]+)?` to `${1}***`
3. `[A-Za-z0-9_-]{20,}` to `***`, only when the match has a digit (use `ReplaceAllStringFunc`).

- [ ] **Step 4: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./board/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add board/text.go board/text_test.go
git commit -m "feat(board): add coarse time, text fit, folder and secret mask" -- board/text.go board/text_test.go
```

### Task 5: State icons

**Files:**
- Create: `icons/icons.go`
- Test: `icons/icons_test.go`

**Interfaces:**
- Consumes: `agents.Word` (Task 1).
- Produces: `func Draw(c *screen.Canvas, x, y, n int, w agents.Word)`: an n x n icon with its top-left at (x, y).

- [ ] **Step 1: Write the failing tests**

```go
func TestDrawStaysInBox(t *testing.T)  // for each Word and n in {16, 20, 24, 32}: Draw on a 64x64 canvas at (8, 8);
                                       // every ink pixel is inside image.Rect(8, 8, 8+n, 8+n); ink count > 0
func TestNeedsYouIsFilled(t *testing.T) // at n = 24, the NeedsYou icon has more ink than the Working icon
```

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./icons/`
Expected: FAIL, `undefined: Draw`.

- [ ] **Step 3: Implement `icons/icons.go`**

The approved look from the brainstorm mockup. Own drawing by the SF Symbols rules; no Apple artwork.

```go
// line paints a w px thick line from (x0, y0) to (x1, y1), in fractions of the icon size n.
func line(c *screen.Canvas, ox, oy, n int, x0, y0, x1, y1 float64, w int, ink bool) {
	steps := n * 2
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		x := ox + int(math.Round((x0+(x1-x0)*t)*float64(n)-float64(w)/2))
		y := oy + int(math.Round((y0+(y1-y0)*t)*float64(n)-float64(w)/2))
		for dx := 0; dx < w; dx++ {
			for dy := 0; dy < w; dy++ {
				set(c, x+dx, y+dy, ink) // SetColorIndex 1 for ink, 0 for paper
			}
		}
	}
}

func Draw(c *screen.Canvas, x, y, n int, k agents.Word) {
	r := float64(n) / 2
	cx, cy := r-0.5, r-0.5
	for py := 0; py < n; py++ {
		for px := 0; px < n; px++ {
			d := math.Hypot(float64(px)-cx, float64(py)-cy)
			switch {
			case k == agents.NeedsYou && d <= r-0.3:
				set(c, x+px, y+py, true)
			case d <= r-0.3 && d >= r-2.3:
				if k == agents.Idle { // dashed ring: 12 segments, every second one left out
					seg := int((math.Atan2(float64(py)-cy, float64(px)-cx) + math.Pi) / (2 * math.Pi) * 12)
					if seg%2 == 1 {
						continue
					}
				}
				set(c, x+px, y+py, true)
			}
		}
	}
	w := 2
	switch k {
	case agents.NeedsYou: // "!" cut out of the filled circle
		bw := w
		if n >= 24 {
			bw = w + 1
		}
		line(c, x, y, n, 0.5, 0.22, 0.5, 0.52, bw, false)
		line(c, x, y, n, 0.5, 0.74, 0.5, 0.75, bw, false)
	case agents.Blocked: // two pause bars
		line(c, x, y, n, 0.39, 0.32, 0.39, 0.68, w, true)
		line(c, x, y, n, 0.61, 0.32, 0.61, 0.68, w, true)
	case agents.Done: // check mark
		line(c, x, y, n, 0.29, 0.52, 0.44, 0.67, w, true)
		line(c, x, y, n, 0.44, 0.67, 0.72, 0.35, w, true)
	case agents.Working: // three dots
		for _, fx := range []float64{0.3, 0.5, 0.7} {
			line(c, x, y, n, fx, 0.5, fx, 0.5, w+1, true)
		}
	}
}
```

- [ ] **Step 4: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./icons/`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add icons/icons.go icons/icons_test.go
git commit -m "feat(icons): draw the five state icons" -- icons/icons.go icons/icons_test.go
```

### Task 6: Board paint

**Files:**
- Create: `board/board.go`, `board/testdata/agents.json`, `board/testdata/board-800x480.png`, `board/testdata/board-400x300.png`
- Test: `board/board_test.go`

**Interfaces:**
- Consumes: `agents.Model`, `agents.Row`, `agents.StateWord` (Tasks 1, 2); `icons.Draw` (Task 5); `Coarse`, `Fit`, `Folder` (Task 4).
- Produces: `func Paint(c *screen.Canvas, m agents.Model, now time.Time)`. `now.Location()` sets the HH:MM zone.

Fixture `board/testdata/agents.json` holds a list-agents result, `{"agents": [...]}`, made-up data.
`now = 2026-12-07T14:32:00Z`; `agent_state_at = now - age` in Unix nanoseconds. `root` is `{"session":"s","window":"<lead>"}`.

| window_id | name | state | age | cwd | other fields |
|---|---|---|---|---|---|
| w1 | release prep | needs_input | 4m | /work/webshop | subagents 2, message `"Allow Bash?\ngit push origin release-1.2 --token=ghp_a1B2c3D4e5F6g7H8i9J0"` |
| w2 | api tests | working | 3m | /work/webshop | root w1 |
| w3 | docs pass | working | 12m | /work/webshop | root w1, blocked_by "w1" |
| w4 | data import | working | 18m | /work/etl | |
| w5 | schema check | done | 5m | /work/etl | root w4, finished_unread |
| w6 | load test | working | 7m | /work/etl | root w4 |
| w7 | index rebuild | working | 9m | /work/etl | root w4 |
| w8 | vacuum | idle | 30m | /work/etl | root w4 |
| w9 | audit fixes | done | 1m | /work/display-lib | finished_unread |
| w10 | notes cleanup | idle | 1h | /work/notes | |
| w11 | billing sync | limit_reached | 40m | /work/billing | limit_resets "2026-12-07T15:00:00Z" |
| w12 | a very long pane name that does not fit in its column | working | 25m | /work/a-folder-name-that-is-far-too-long-for-the-board | |
| w13 | deploy check | needs_input | 2m | /work/deploy | message "Continue?" |

Expected model: "5 of 11 agents working"; tiles 3, 1, 2, 5; rows billing sync, release prep (+2),
docs pass, api tests, deploy check, data import, schema check (+3), audit fixes, long name, notes
cleanup; at 800 x 480 the board shows 7 rows and "+3 more"; overlay release prep, 1 more.

Layout, from the approved mockup (`lay` is the box `c.FullView` returns; offsets hold at every size):

| Part | Rule |
|---|---|
| Title bar | `lay := c.FullView("", instance)`; bar = `image.Rect(lay.Min.X, lay.Max.Y+10, lay.Max.X, lay.Max.Y+50)`; working icon 20 at (bar.Min.X+10, bar.Min.Y+10); `c.StrokedText(bar.Min.X+38, bar.Min.Y+13, screen.TitleBarText, "Agents")` |
| Instance | `"<Last.Name> <StateWord> HH:MM  \|  updated HH:MM"` (Last's StateAt time, then now); "updated HH:MM" alone when Last is nil; cut with `Fit` so it ends right of "Agents" |
| Top line | `screen.ValueBase` at (lay.Min.X, lay.Min.Y): "N of M agents working", or "No agents working" when Active is 0 |
| Tiles | `screen.Columns(image.Rect(lay.Min.X, lay.Min.Y+52, lay.Max.X, lay.Min.Y+110), 4, screen.GapMedium)` in order NeedsYou, Blocked, Done, Working. `StrokeRounded(r, 10)`; NEEDS YOU also `r.Inset(1)` radius 9 and `r.Inset(2)` radius 8. Icon 24 at (r.Min.X+12, r.Min.Y+17); label (upper case word) `screen.LabelBase` at (r.Min.X+44, r.Min.Y+21), left out when it does not fit; count `screen.ValueSmall` right-aligned at r.Max.X-12, top r.Min.Y+14 |
| Rows | first row top `lay.Min.Y+126` (below the last block drawn + 16 when a block is left out); step 36; a row fits when `y+30 <= lay.Max.Y` |
| Row | x0 = lay.Min.X+4, child x0 = lay.Min.X+34 with tree line `Fill(Rect(lay.Min.X+12, y-12, lay.Min.X+14, y+10))` and `Fill(Rect(lay.Min.X+12, y+8, lay.Min.X+28, y+10))`. Icon 20 at (x0, y). Name at x0+30: TRMNL21 Bold (`screen.Style{Font: screen.TRMNL21Bold, Size: 21, LineHeight: 21}`) for NEEDS YOU, else `screen.TitleBase`. "+N" (`Subagents` on a lead, `More` on a collapsed child) in `screen.LabelBase` 10 px after the name. Folder `screen.LabelBase` at (lay.Min.X + lay.Dx()*42/100, y+2). State word at lay.Min.X + lay.Dx()*74/100, same style as the name. Age (`Coarse`) `screen.TitleBase` right-aligned at lay.Max.X. `c.Divider(lay.Min.X, y+29, lay.Dx())` |
| Narrow | `lay.Dx() < 600`: no folder column; state word at lay.Min.X + lay.Dx()*60/100 |
| Cuts | each text is cut with `Fit` to end 10 px before the next column |
| More | rows do not all fit: the last slot shows "+N more" (`screen.TitleBase`), N = agents in the rows not shown (`1 + More` each) |
| Blocks | top line, tiles, rows: a block that does not fit inside `lay` is left out |

- [ ] **Step 1: Write the fixture and the failing tests**

```go
var update = flag.Bool("update", false, "write the golden PNG files")
var now = time.Date(2026, 12, 7, 14, 32, 0, 0, time.UTC)

func fixture(t *testing.T) agents.Model  // decode testdata/agents.json, return agents.Build(list, now)
func golden(t *testing.T, c *screen.Canvas, name string)
                                         // -update: png.Encode(c.Paletted) to testdata/name;
                                         // else decode testdata/name and compare every pixel (ink or paper)

func TestBoardGolden(t *testing.T)      // sizes 800x480 and 400x300: NewSize, Paint(c, fixture(t), now), golden "board-WxH.png"
func TestBoardSmall(t *testing.T)       // 296x128: no panic; at least one ink pixel in rows 10 to 52 (the top line)
func TestBoardEmpty(t *testing.T)       // Paint(c, agents.Build(nil, now), now) at 800x480: no panic
func TestTopLine(t *testing.T)          // topLine(agents.Model{}) == "No agents working";
                                        // topLine(agents.Model{Working: 5, Active: 11}) == "5 of 11 agents working"
func TestInstance(t *testing.T)         // instance(fixture(t), now) == "audit fixes done 14:31  |  updated 14:32";
                                        // instance(agents.Model{}, now) == "updated 14:32"
func TestFitRows(t *testing.T)          // fitRows(10 rows with More 0, 4) -> 3 shown, more 7;
                                        // a hidden row with More 3 adds 4; fitRows(3 rows, 4) -> 3 shown, more 0
```

`topLine`, `instance` and `fitRows(rows []agents.Row, slots int) (shown []agents.Row, more int)` are unexported helpers in `board/board.go`.

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./board/`
Expected: FAIL, `undefined: Paint`.

- [ ] **Step 3: Implement `Paint` and the helpers in `board/board.go`**

- [ ] **Step 4: Make the golden files and look at them**

Run: `~/.local/bin/capped go test ./board/ -run TestBoardGolden -update`
Then open both PNG files. Compare `board-800x480.png` with `docs/design/board.png`: same parts, same
places, no text that runs into the next column. Fix and run again until it matches.

- [ ] **Step 5: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./board/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add board/board.go board/board_test.go board/testdata/agents.json board/testdata/board-800x480.png board/testdata/board-400x300.png
git commit -m "feat(board): paint the agent board at any size" -- board/board.go board/board_test.go board/testdata/agents.json board/testdata/board-800x480.png board/testdata/board-400x300.png
```

### Task 7: NEEDS YOU overlay and shadow

**Files:**
- Create: `board/overlay.go`, `board/testdata/overlay-800x480.png`, `board/testdata/overlay-400x300.png`
- Test: `board/overlay_test.go`

**Interfaces:**
- Consumes: `Paint` (Task 6), `Mask`, `Fit`, `Folder`, `Coarse` (Task 4), `icons.Draw` (Task 5).
- Produces:
  ```go
  func Shade(c *screen.Canvas, share float64)
  func Overlay(c *screen.Canvas, a agents.Agent, more int, now time.Time)
  func Frame(c *screen.Canvas, m agents.Model, now time.Time) // Paint, then Shade(c, 0.40) and Overlay when m.Overlay != nil
  ```

Shade: ordered 4x4 Bayer pattern `{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}`. A pixel
turns to ink when `(bayer[y%4][x%4]+0.5)/16 < share`. Ink stays ink.

Overlay layout (`r` is the box; `x = r.Min.X+20`; each part is left out when its bottom is below `r.Max.Y-8`):

| Part | Rule |
|---|---|
| Box | width `min(620, W-40)`, height `min(260, H-40)`, centred. `Fill(r, screen.White, 12)`, then `StrokeRounded(r.Inset(i), 12-i)` for i 0 to 2 |
| Head | NeedsYou icon 24 at (r.Min.X+18, r.Min.Y+14); "NEEDS YOU" TRMNL21 Bold at (r.Min.X+52, r.Min.Y+17); "<name>  <Coarse age>" TRMNL21 Bold right-aligned at r.Max.X-20, the name cut to fit; rule `Fill(Rect(r.Min.X+3, r.Min.Y+50, r.Max.X-3, r.Min.Y+52), screen.Black, 0)` |
| Question | `screen.ValueSmall` at (x, r.Min.Y+66), cut to `r.Dx()-40` |
| Command | when not empty: `StrokeRounded(Rect(x, r.Min.Y+110, r.Max.X-20, r.Min.Y+170), 8)`; command TRMNL21 Bold at (x+12, r.Min.Y+120); "in <folder>" `screen.LabelBase` at (x+12, r.Min.Y+146). When empty: "in <folder>" at (x, r.Min.Y+120), no box |
| More | `more > 0`: "+N more need you" `screen.LabelBase` at (x, r.Min.Y+180) |
| Hint | "Review it on the machine." `screen.LabelBase` at (x, r.Max.Y-40). Phase 5 (buttons) adds "Button 2: go to the pane." |

Question and command come from `splitMessage(Mask(a.Message))`: the first non-empty line is the question; the
other non-empty lines, joined with one space, are the command.

- [ ] **Step 1: Write the failing tests**

```go
func TestShade(t *testing.T)          // 8x8 white canvas, Shade(c, 0.40) -> 24 ink pixels;
                                      // 8x8 canvas filled black, Shade(c, 0.40) -> 64 ink pixels
func TestSplitMessage(t *testing.T)   // "Allow Bash?\ngit push" -> ("Allow Bash?", "git push")
                                      // "Just one line" -> ("Just one line", ""); "" -> ("", "")
                                      // "\n\nQ\nC1\nC2" -> ("Q", "C1 C2")
func TestOverlayGolden(t *testing.T)  // 800x480 and 400x300: Frame(c, fixture(t), now), golden "overlay-WxH.png"
func TestOverlaySmall(t *testing.T)   // 296x128: Frame with the fixture, no panic
```

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./board/`
Expected: FAIL, `undefined: Shade`.

- [ ] **Step 3: Implement `board/overlay.go`**

- [ ] **Step 4: Make the golden files and look at them**

Run: `~/.local/bin/capped go test ./board/ -run TestOverlayGolden -update`
Open both files. Compare `overlay-800x480.png` with `docs/design/overlay.png`. The token in the command
shows as `--token=***`. The line "+1 more need you" shows.

- [ ] **Step 5: Run the tests to make sure they pass**

Run: `~/.local/bin/capped go test ./board/`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add board/overlay.go board/overlay_test.go board/testdata/overlay-800x480.png board/testdata/overlay-400x300.png
git commit -m "feat(board): paint the needs-you overlay over a 40% shadow" -- board/overlay.go board/overlay_test.go board/testdata/overlay-800x480.png board/testdata/overlay-400x300.png
```

### Task 8: `stillboard render` command

**Files:**
- Create: `cmd/stillboard/main.go`
- Modify: `.gitignore` (add `/stillboard`, the built binary)
- Test: `cmd/stillboard/main_test.go`

**Interfaces:**
- Consumes: `agents.SocketPath`, `agents.List`, `agents.Build` (Tasks 2, 3); `board.Frame` (Task 7).
- Produces: `func render(args []string, stderr io.Writer) int` (the exit code). `main` runs `render` for
  `stillboard render ...`. Any other command prints `usage: stillboard render -o FILE.png [-w W -h H]` and exits 2.

- [ ] **Step 1: Write the failing tests**

```go
func TestRenderNeedsOut(t *testing.T)   // render(nil, &buf) == 2; buf has "-o FILE.png is needed"
func TestRenderBadSize(t *testing.T)    // render([]string{"-o", "x.png", "-w", "50"}, &buf) == 2; buf has "100 to 4000"
func TestRenderNoTuios(t *testing.T)    // t.Setenv("TUIOS_SOCKET", filepath.Join(t.TempDir(), "none.sock"));
                                        // render([]string{"-o", filepath.Join(t.TempDir(), "x.png")}, &buf) == 1;
                                        // buf has "tuios is not running"; no file written
```

- [ ] **Step 2: Run the tests to make sure they fail**

Run: `~/.local/bin/capped go test ./cmd/stillboard/`
Expected: FAIL, `undefined: render`.

- [ ] **Step 3: Implement `cmd/stillboard/main.go`**

Flags `-o` (required), `-w` (default 800), `-h` (default 480); size 100 to 4000 px. Then
`agents.List` with a 5 s context, `agents.Build(list, time.Now())`, `screen.NewSize(w, h, false)`,
`board.Frame`, `png.Encode(f, c.Paletted)`. Every error goes to stderr as one line, exit 1.

- [ ] **Step 4: Run all tests**

Run: `~/.local/bin/capped go vet ./... && ~/.local/bin/capped go test ./...`
Expected: PASS.

- [ ] **Step 5: Render the live tuios state**

Run: `~/.local/bin/capped go run ./cmd/stillboard render -o "$SCRATCH/live.png"` and
`~/.local/bin/capped go run ./cmd/stillboard render -o "$SCRATCH/live-400.png" -w 400 -h 300`
(`$SCRATCH` is the session scratchpad). Expected: exit 0, two PNG files. Open them. The rows match
`tuios list-agents --all-sessions`. Do not commit these files: they hold real pane names.

- [ ] **Step 6: Commit**

```bash
git add cmd/stillboard/main.go cmd/stillboard/main_test.go
git commit -m "feat: add the stillboard render command" -- cmd/stillboard/main.go cmd/stillboard/main_test.go .gitignore
```

- [ ] **Step 7: Show the person**

Show the golden PNGs and the live PNG on a page (as for the mockups). Send a frame to the display only
when the person says yes, with the device lock.
