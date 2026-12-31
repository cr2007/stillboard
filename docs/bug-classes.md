# Bug classes of the fix commits

This table puts each of the 128 `fix:` commits on `main` (up to `cf99a5f`) in one class, by the rule that broke.
Each class with Go code has one property test that states the rule for all inputs. The test seeds hold the old
failing inputs. "Fails at" names a fix whose parent code makes the property test fail: at that commit, or on the
current code with only that fix taken out (where the test does not build on the old code).

Run a fuzz target: `go test -run '^$' -fuzz '^FuzzX$' -fuzztime 3m ./pkg`. A rapid test runs in the normal
`go test`; `-rapid.checks=N` gives more cases.

| Class | Commits | Rule | Property test | Fails at |
|---|---|---|---|---|
| A. Text cut | 3: 535c81e c647d6b 2cf3795 | A cut text keeps the start (and the end for `fitMiddle`) of the input, fits in w px, and has no space cluster next to "...". | `board/fit_prop_test.go` `FuzzFitCut` | 535c81e^ |
| B. Parts out of their box | 16: d28c891 52f9a91 ad5f044 3e5ab4f a982139 cad886f f88410c 9187ea5 264f843 c203635 5390439 23f2e09 61258fe f09e603 623c430 508964e | For any panel size and agents, a frame does not depend on the old canvas, the board keeps its ink in the frame margin, and the NEEDS YOU box keeps its ink in the box. | `board/layout_prop_test.go` `TestPaintPropClears`, `TestPaintPropMargin`, `TestOverlayPropInBox` | 52f9a91^, ad5f044^ |
| C. Labels | 4: 04aded7 c7a4a57 8001f4e c5317b6 | Each row, subagent rows too, shows a label with ink in its font, and no two pane rows show the same label. | `board/label_prop_test.go` `TestLabelProp` | 8001f4e^, c7a4a57^ |
| D. Message forms | 4: 7e1f8c1 043e505 8477498 7328105 | Any message gives a trimmed one-line question and command. The hook form gives the tool and the detail with any space round the colon. A path start or one token with "/" is a path. | `board/message_prop_test.go` `FuzzParseMessage` | 043e505^, 7328105^, 8477498^ |
| E. Right-to-left text | 3: 59529ba 4b30725 0de5267 | Shaping only reorders runes and gives a letter a form of itself: NFKC keeps the text, a letter that does not join keeps its form, a number stays in reading order. | `board/shape_prop_test.go` `FuzzShape` | 59529ba^, 4b30725^ |
| F. Secrets on the panel | 2: 3c8c6b8 2ce54cb | A secret in any known command form does not show after `Mask`, with any text round it. | `agents/mask_prop_test.go` `FuzzMaskSecret` | 2ce54cb^ |
| G. Address and name in logs | 2: 7483a61 5d8247a | Any device name, raw bytes too, the address in any form and each key file name leave an error text in `display.Scrub`. | `display/scrub_prop_test.go` `FuzzScrub`; `cmd/buttontest/scrub_prop_test.go` `FuzzPrinterScrub` | 7483a61^ |
| H. Config read and save | 5: 75037da ad27b30 3e574a6 57ffd81 5a44dc4 | `Parse` gives an error or a config with each value in range that saves and parses back the same. `File.Get` keeps the last good config for a bad, missing or unreadable file and gives a read error at each try. | `config/config_prop_test.go` `FuzzConfigParse`, `TestFileProp` | 3e574a6^, ad27b30^ |
| I. Cached display size | 3: 77c2914 fd83dc6 a439d58 | `LoadSize` gives `DefaultSize` or a monochrome size of 1 to 4000 px with a right-angle rotation, which saves and loads back the same. | `display/size_prop_test.go` `FuzzLoadSize` | 77c2914^, fd83dc6^ |
| J. BLE link | 3: 9cbc4ee b8f5cb5 f470ba7 | For any order of sends, polls, early connects, lost links, refusals, scan reports and other displays, the link keeps its first address, sends no frame to another display, holds the lock only while a link is open, and writes no file but `display.json`. | `display/link_prop_test.go` `TestLinkProp` | 9cbc4ee^ |
| K. Chirps | 5: 9589973 dd53b94 76f3d1e ce09527 75638ef | Each wait of a pane gets one decision, when it first shows in the overlay; it keeps its identity through a start time that becomes known, focus and other overlays. | `alert/chirp_prop_test.go` `TestChirpProp` | 9589973^, dd53b94^, 76f3d1e^, ce09527^ |
| L. Send gap and tick | 7: 12a17d7 35afd46 52c875a 97314a0 ee38527 737a155 5d1f652 | A retry in a round of 3 comes 10 s or more after the failed try, any other try 30 s or more after the try before, and a change on a working link shows within 45 s. | `loop/gap_prop_test.go` `TestSendGapProp` | 12a17d7^, 35afd46^ |
| M. View schedules and time | 5: c809ac5 7fd1a76 f289055 4e2b703 5bdf08b | In any time zone and after any answer, the next fetch is after now and within 1 h, it does not move when asked again, it is due when asked at its time, and good data comes back by the next local midnight. | `views/contrib/schedule_prop_test.go` `TestScheduleProp` | c809ac5^, f289055^ |
| N. View data across edits | 7: abb4f77 703ac88 ff73dd0 0e0aee6 1996f77 d30f501 6cc33f3 | After any config edit, `Sync` runs the needed views; an entry that did not change (on aside) keeps its runner, a changed one carries the old data. | `views/sync_prop_test.go` `TestSyncProp` | 703ac88^ |
| O. Stock answers | 3: 9003590 cd6d82a a8904d4 | Any body gives an error or up to 30 sorted unique dates with prices above 0. A daily limit text gives the daily limit. A price rounds once to 2 decimals. | `views/stocks/parse_prop_test.go` `FuzzStockParse`, `FuzzStockPrice` | 9003590^, cd6d82a^, a8904d4^ |
| P. Modes, paths and origins | 10: 9df51ad 01b9c1b 5eaec41 cf5de5b c294d28 6efcb41 7aaaff0 bf7142d ac9bc8d b7141c4 | The client dials a socket only in a folder with no group or other bits. The config and log folders become 0700, `crash.log` 0600, and a runtime folder counts only at 0700. The window takes only URLs at its origin. | `agents/sockdir_prop_test.go` `TestDialFolderProp`; `app/private_prop_test.go` `TestPrivateProp`; `app/origin_prop_test.go` `FuzzSameOrigin` | c294d28^ |
| Q. Signals and process end | 10: 913d786 219e88c 6914c32 bde4de1 9fc86da 55a8d8f edf19c3 04935f9 e47b42c 52b7c98 | For each of the 39 sequences of up to 3 quit signals, the first starts the stop frame, a later SIGINT or SIGTERM quits at once, and a later SIGHUP does not stop the stop frame. | `cmd/stillboard/signal_prop_test.go` `TestSignalSequences` (all sequences, not random) | 913d786^ |
| R. Agent tree | 2: e1c8ad7 c3b2d32 | Any order of the same agents gives the same model, and a subagent row stands under the pane that owns it. | `agents/build_prop_test.go` `TestBuildProp` | c3b2d32^ (with `-rapid.checks=5000`), e1c8ad7^ |
| S. Button presses | 3: db6c5f5 80ed52c 0d6c1f5 | The spec part owns this class: the press-count protocol and its TLA+ model. | See the spec branch (`deep/spec`); no test here. | |
| T. App page (HTML, CSS, TS) | 20: c52c739 69f4fb2 2caf271 62b4c8a cca4482 ced15ff 91e1f38 6aa66b8 225dead 576df16 32c36a8 233f5ee bf1ef19 2b8bddf a3d65ba 0d84c58 f136390 dc3dd69 348e9bc 28f8aa3 | Layout, states and text of the app window. | No Go property; `frontend/e2e` guards them. | |
| U. Icons and fonts | 5: 54e3644 508d8e0 2782ca7 9126f07 7fb947e | Each icon mark is centred; the CJK subset keeps its kerning. | `icons.TestMarksCentred` checks every icon; `fonts.TestFusionKerning`. | |
| V. Release, CI, dependencies | 6: 6c52a31 9da9c2b c3fa822 8138779 3f78ac2 6737dc4 | Workflow files and module versions. | No Go property. | |

## New failures that these tests found

Each one has its input as a seed or in `testdata/fuzz`, and a fix commit.

- A: `fitMiddle` kept a tab or another white space cluster next to the dots (`FuzzFitCut`).
- B: the compact top line got 2 px too much room and ran into the right margin (`TestPaintPropMargin`).
- E: a paragraph separator such as `\r` in a line turned the numbers after it (`FuzzShape`).
- G: a device name with invalid UTF-8 made `scrub` panic, in the link and in the button test tool (`FuzzScrub`).
- G: in the button test tool, a name that starts with invalid bytes joined a lead byte before it into one rune, and
  the line kept the raw name (`FuzzPrinterScrub`).
- H: `"tickers": []` did not save and parse back the same, so `Sync` saw a change (`FuzzConfigParse`).
- T: two window faults came up when the e2e tests were joined into one test per task. A good save of a control
  that had failed kept its old error (41d5a43), and a failed save reset the number field that the person typed in,
  so the typed value was lost (6781ec2). The failed-save task test in `frontend/e2e/app.test.ts` has both.

Two failures were in a test, not in the code. `FuzzShape` compared the text under NFKC, which composed a moved mark
with its new neighbour; it now compares under NFKD. `FuzzPrinterScrub` read the end of a `<display>` marker and the
text after it as the name `">0"`; it now reads each marker as one `\x00`.

## Limits of the models

- K: `Decide` sees only the overlay agent. A pane whose wait starts with an unknown time and that gets a new wait
  between two frames looks the same as one wait. The model ends such a wait with a frame.
- R: two agents with the same known start time (in nanoseconds) can give `Last` by list order. The generator gives
  each known time once.
- B: an accent over a capital letter in the top line can go into the top margin. The margin rule skips the top edge.
- E: a segment separator (a tab or U+001F) in a right-to-left line can move the space after it. No rule here
  covers that order.
