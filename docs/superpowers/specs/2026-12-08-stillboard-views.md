# stillboard: data views (phase 6)

Date: 2026-12-08. Status: design for review. Nothing is built. Parent: `2026-12-07-stillboard-design.md`,
section "Views (phase 6)".

Mockups: the throwaway program `cmd/viewmock/` (not committed) paints each option with the real `screen`
package at 800 x 480, 480 x 800 and 296 x 128, plus one 2x2 mashup. The PNGs are in the session scratchpad
folder `views-mock/` (may be gone). Contributions and repositories use real data from the local `gh`, so
the PNGs are not committed. Stock prices in the mock are invented.

## Shared parts

### How a view plugs in

The agents board stays as it is: events, overlay, chirp. A data view is a second kind of view next to it.

```go
// package views
type View interface {
	Name() string                                               // config name: "contributions", "repos", "stocks"
	Fetch(ctx context.Context, now time.Time) error             // gets new data; keeps the last good data on error
	Paint(c *screen.Canvas, box image.Rectangle, now time.Time) // compact layout when box is small
	Bar(now time.Time) (title, instance string)                 // title bar text, with the error state
	Next(now time.Time) time.Time                               // next fetch or time tick
}
```

- Each view that is on has one goroutine: wait for `Next`, call `Fetch`, then send a trigger to the loop on
  the existing triggers channel. A mutex guards the data. A view fetches also when it is not on the display,
  so a switch shows fresh data at once.
- The loop keeps the index of the current view. For "agents" it draws `board.Frame` as today. For a data
  view it draws the shared title bar, then `Paint` in the layout box, then the NEEDS YOU overlay when
  `Model.Overlay` is set. The loop watches tuios in every view.
- The send policy does not change. An agent change that does not change the shown frame sends nothing,
  because the frame compare finds no change. A change in time values only (ages, "updated HH:MM") waits
  for a tick, as on the board.
- The title bar code (full 40 px bar, compact 22 px bar) moves from `board` to a shared function that takes
  the title, the instance and an icon.
- `Paint` takes a box, not the canvas. The compact layout is for a box under 180 px high or under 300 px
  wide: a strip panel and a mashup quadrant get the same layout.
- A view switch changes more than 20% of the pixels, so it is a full refresh (4.8 s).
- Pages: none in phase 6. Button 3 (phase 5) can add pages later.

### 2x2 mashup

Mock: `mashup-800x480.png`. Each quadrant is 365 x 173 px after its 32 px title bar. Each view paints its
compact layout there: 7 agent rows, 4 months, 7 repositories, 6 tickers. It works with no extra layout code.

Do not build it in phase 6 (call by Claude):
- The agents quadrant changes often, so the mashup sends at the rate of the agents board.
- Each quadrant shows only the strip layout. A full view shows more.
- It needs its own config (which 4 views) and its own app preview.

Because `Paint` takes a box, a later "mashup" view costs about 20 lines.

### Failure states (all views)

| Case | Sign | What shows |
|---|---|---|
| No data yet (first start) | none | No frame until the first fetch ends or fails. |
| No network | fetch error | Last good data. Instance: "offline, data HH:MM" (or the date when older than a day). |
| `gh` not found | `exec.ErrNotFound` | Notice frame in the board style: "Install the GitHub CLI (gh)". |
| `gh` not logged in | exit code 4 | Notice frame: "Run gh auth login on this machine". |
| GitHub rate limit | `rateLimit.remaining` is 0 | Last good data, instance "rate limit, data HH:MM". Next try after `resetAt`. |
| Stock key missing or wrong | `Error Message` field | Notice frame: "Set the stock key in the app". |
| Stock rate limit | `Note` or `Information` field, no data | Last good data, instance "limit, data DATE". Next try the next day. |
| Unknown ticker | no series | The row shows the symbol and "no data". |

A view never shows old data without a sign: the instance gives the data time when a fetch failed.

### Privacy (desk display, colleagues can see it)

- stillboard never reads the GitHub token. It runs `gh`, and `gh` uses its own key store.
- No GitHub login name on the display.
- Repositories: public only by default. Forks and archived repositories never show. Private names can tell
  client or personal work, so they need `"private": true`.
- Stocks: symbols, prices and changes only. No share counts, no position values.
- The stock API key: own file `stillboard/stocks.key` next to `config.json`, mode 0600, set in the app.
  Never in `config.json` (the app has "Copy path"), never in logs.
- Data stays in memory, as the board frame does. No cache file in phase 6.

### Config

Extend the existing `views` list. The order of the list is the order of the views. Flat optional fields on
`config.View`; `Parse` stays strict (unknown fields are errors).

```json
"views": [
  { "name": "agents", "on": true },
  { "name": "contributions", "on": true },
  { "name": "repos", "on": true, "private": false, "active_days": 30 },
  { "name": "stocks", "on": false, "tickers": ["AAPL", "MSFT"], "fetch_at": "06:00" }
]
```

| Field | View | Default | Rule |
|---|---|---|---|
| `name` | all | | One of `agents`, `contributions`, `repos`, `stocks`. Each name at most once. |
| `on` | all | `agents` on, others off | At least one view is on, else `agents` stays on. |
| `private` | repos | false | Show private repositories. |
| `active_days` | repos | 30 | Show repositories pushed in the last N days (1 to 365). |
| `tickers` | stocks | empty | 1 to 6 symbols in the form of the source (`RELIANCE.BSE`). |
| `fetch_at` | stocks | `06:00` | Local time of the daily fetch. |

No layout field: each view has one layout (see the questions). No host field: `gh` uses `github.com`.

The app: the Views group enables the built views. Stocks gets a tickers field and a key field.

## Contribution graph

Data: one `gh api graphql --hostname github.com` call, `viewer.contributionsCollection.contributionCalendar`
(53 weeks of days, with counts). Cost 1 point of 5000 an hour.

Levels: own quartiles of the days with contributions in the year, not the GitHub levels. GitHub levels follow
the busiest day, so one busy day puts most active days in level 1 and the greys do not spread.

Greys (no text on grey): no contribution is a 2 x 2 dot, so the month keeps its shape. Levels 1 to 4 are
`Gray60`, `Gray45`, `Gray25` and black, each in a 1 px frame. Cells under 9 px: dot, `Checker`, black.
Today has a 1 px ring.

Layout options:
- A: month tiles as wall calendars (weeks are rows, Sunday first). The month name and its total over each
  tile. Top line: the year total ("N contributions") and "N day streak". 12 months in 6 x 2 (wide) or
  3 x 4 (tall). The strip shows the last 4 months. Mock: `contrib-A-*.png`.
- B: three tiles (YEAR, STREAK, MONTH), then the months as GitHub-style blocks (weekdays are rows), then a
  line with the best day and the active days. Mock: `contrib-B-*.png`. On the strip the cells are 3 px and
  read as a texture only.

Proposed: A.

Refresh: fetch every 60 minutes. Send only on a change. Time tick at 00:00 (the today ring moves).
About 1 to 10 frames a day.

## Repositories

Data: one `gh api graphql` call: `viewer.repositories(first: 40, ownerAffiliations: OWNER, orderBy: PUSHED_AT)`
with name, privacy, fork, archived, stars, open issues, open pull requests, last push, primary language and
`defaultBranchRef.target.statusCheckRollup.state`. Cost 1 point.

Filter: public, not a fork, not archived, pushed in the last `active_days`. Without the day limit, an old
repository with a failing default branch stays at the top for months.

CI state to icon (the board icons): failure or error = needs-you icon, success = done, pending = working,
no checks = idle.

Layout options:
- A: the agents board style. Top line "No CI failures" or "1 repo failing". Tiles OPEN PRS, ISSUES, STARS.
  Rows: icon, name, language, "1 PR, 1 issue", stars, age of the last push. Failing rows first and bold.
  The strip shows a short top line and 4 rows. Mock: `repos-A-*.png`, failing state
  `repos-A-800x480-failing.png` (invented failure).
- B: one card per repository (6 wide, 5 tall, 2 on the strip): name, CI icon, language, push age, counts.
  Mock: `repos-B-*.png`.

Proposed: A. It shows more repositories, puts failures first and matches the board.

Ages in whole days ("today", "2d", "3w", "2mo"), not hours (the mock shows hours). Then the time values
change once a day.

Refresh: fetch every 15 minutes. Send only on a change. Time tick at 00:00. About 1 to 20 frames a day.

## Stock prices

Data source research (public docs only, 2026-12-08):

| Source | Key | Free limit | Terms for a personal desk display | Reliability |
|---|---|---|---|---|
| Stooq CSV | yes since early 2026, from a CAPTCHA page | daily limit, number not published | no published API terms | unofficial; the 2026 key change broke clients |
| Yahoo chart endpoint | no (sometimes cookie and crumb) | not published, HTTP 429 | terms forbid automated access (section 2(d)(ix)) | unofficial, changes without notice |
| Alpha Vantage | yes, free | 25 requests a day | personal, non-commercial use allowed; "monitoring" is named | official; free quotes are end of day; daily series (100 days) free; global exchanges |
| Finnhub | yes, free | 60 calls a minute, US only | personal use only, no redistribution | official; quote free; daily candles premium |
| Twelve Data | yes, free | 8 a minute, 800 a day | Basic is "not licensed for commercial use"; covers "internal non-display usage" | official; US equities, forex, crypto |

Sources: alphavantage.co/support, alphavantage.co/terms_of_service, alphavantage.co/documentation,
finnhub.io/pricing, finnhub.io/terms-of-service, twelvedata.com/pricing,
legal.yahoo.com/us/en/yahoo/terms/otos, pandas-datareader issue 1012 (Stooq key).

Recommended: Alpha Vantage. Its terms allow this use. One `TIME_SERIES_DAILY` call per ticker per day gives
the last close, the change and the 30-day line. It covers non-US exchanges. With 6 tickers, 25 calls leave
room for retries. Limit: end of day only. If the person wants intraday US prices: Finnhub `/quote` every
15 minutes in market hours, and the line comes from closes that stillboard keeps (no free history).

Layout options:
- A: one row per ticker: symbol, 30-day line, last close, change in percent and in money with a triangle.
  Mock: `stocks-A-*.png`.
- B: one tile per ticker (3 x 2 wide, 2 x 3 tall, 3 on the strip): symbol, change, large price, 30-day line
  with `Gray70` under it (no text on the grey). One price size for all tiles. Mock: `stocks-B-*.png`.

Proposed: B. The large price reads from across the desk.

The instance shows the date of the newest close ("close Mon 7 Dec"). A ticker with an older close shows its
date. No currency sign: the person knows the markets.

Refresh: fetch once a day at `fetch_at`, and at start. Send only on a change. About 1 frame on each market
day, 0 on weekends.

## Battery against the agents board

The display cost is per frame and per connect. The fetches use the network of the machine, not the display.

| View | Fetch | Frames |
|---|---|---|
| agents | tuios events | 12 to 26 an hour at work, 0 on a quiet night |
| contributions | every 60 min | 1 to 10 a day |
| repos | every 15 min | 1 to 20 a day |
| stocks | once a day | 1 on a market day |

A data view on the display costs about 1/10 to 1/100 of the agents board. A NEEDS YOU overlay still sends
its frames on every view.

## Tests

- Golden PNGs for each view at 800 x 480, 480 x 800 and 296 x 128 from invented fixtures in `testdata/`.
- Parse tests for the `gh` JSON and the Alpha Vantage JSON, with the error forms (`Note`, `Information`,
  `Error Message`, `gh` exit code 4).
- Failure frames: offline, not logged in, no key.
- Config: new fields, defaults, bad tickers, duplicate names.
- The loop: a data view with a working agent sends no frame; an overlay over a data view sends.

## Questions for the person

1. Contribution layout: A (calendar month tiles) or B (stat tiles and GitHub-style blocks)?
   Recommendation: A. It reads at all three sizes; B on the strip is a texture.
2. Repository layout: A (board-style list) or B (cards)? Recommendation: A. It shows 8 repositories, puts
   failures first and matches the agents board.
3. Which repositories: public, no forks, no archived, pushed in the last 30 days? Recommendation: yes.
   Private ones only with `"private": true`.
4. Stock prices at end of day (Alpha Vantage, free key, any exchange) or intraday (Finnhub, US only)?
   Recommendation: end of day. One frame a day, and the terms allow it.
5. Which tickers and exchanges? Recommendation: at most 6, symbols only, no holdings.
6. Stock layout: A (rows) or B (tiles)? Recommendation: B.
7. The stock key in its own 0600 file, set in the app? Recommendation: yes, not in `config.json`.
8. The 2x2 mashup in phase 6? Recommendation: no. Keep `Paint` on a box, so it can come later.
9. Phase 6 before the buttons (phase 5): how to switch views? Recommendation: a tray item "Next view" and a
   "Show" action per view in the app. Button 1 calls the same function later.
10. Repository ages in days, not hours? Recommendation: yes. It saves up to 24 frames a day.
