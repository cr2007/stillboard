# Failure coverage map

This map lists the ways that stillboard can fail. Each row gives the code, the test and the model for one failure point.
A model is a TLA+ property in `spec/tla` or a Lean theorem in `spec/lean`.

## How to keep it true

- Add a row for each new failure point.
- Update the row when you add, rename or remove a test or a model.
- Set the status to `test`, `model`, `both` or `gap`. A `gap` row has no direct check.
- When a check covers only a part of the row, write that in brackets.

## Names

- `Loop`, `Link`, `Buttons` and `Settings` names are TLA+ properties or actions. CI runs the models with `scripts/tlc.sh`.
- `Lean` names are theorems. They prove a hand copy of the rule, not the code. CI runs them with `scripts/lean.sh`.
- `e2e` names are short forms of the tests in `frontend/e2e/app.test.ts`. A step is a `// Step N:` comment.

| Short name | Test name |
|---|---|
| start | start: the page loads, draws the frame, waits for a slow status and says when it cannot start |
| send now | send now: the button is busy until the result, and a press that the loop never takes ends after 100 s |
| change a setting | change a setting: it saves, refuses a bad value by its field, sets the theme and keeps hand edits |
| a failed save | a failed save: the control goes back, the error stays, and the next change still saves |
| edit a list | edit a list: views turn on and off, tickers add, refuse, move and remove, and saves go on |
| stock key | the stock key saves unseen, and Fetch now asks and then rests |
| eye button | the eye button shows and hides the display address |
| apply a volume | apply a volume: Cancel undoes it, Apply saves it, and a lost display lets it apply again |
| find a setting | find a setting: the bar filters by words and keywords, and the tabs show one pane |
| alert | the alert: a display that is not found locks Send now, and a keyboard Try again keeps the focus |
| Tab | Tab moves down each pane and Shift+Tab back up, each control in view with a focus ring |
| layout | the layout holds in a short, a wide and a narrow window |

This map comes from code reading. Some rows use only the name and the doc of a test.

## BLE and display link

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| Send to a sleeping panel | Link.connect, Link.Awake | TestSleepGate, TestSleepTime, TestSleepRadioProp | none | test |
| Sleeping panel costs a try or loses a frame, a chirp or a full refresh | loop.send, loop.poll | TestSleepFrameWaits, TestSleepCountsNoTry, TestSleepKeepsForce, TestSleepWakeNoChange, TestSleepProp | none | test |
| Start of a run with a sleeping panel | Link.connect, Link.listen, display.LoadSleep | TestSleepFirstConnect, TestSleepCache, TestLoadSleep | none | test |
| False or missing "not found" for a sleeping panel | Link.silentAfter, loop.poll | TestSleepSilentLimit, TestSilentLimitMissedWake, TestSleepHoldCache, TestSleepRadioProp, TestSleepSilentStatus | none | test |
| Panel falls asleep between ErrSize and the resend | loop.resend | TestSleepAfterErrSize | none | test |
| Reconnect or baseline read on a panel that just answered | Link.Send, Link.fresh, Link.Poll | TestSleepReconnects, TestSleepPollReads | none | test |
| Stop frame for a sleeping panel | loop.stopAt, watchdog.Watch | TestSleepQuit, TestSendStopAsleep, TestCrashAsleepTriesOnce | none | test |
| Held mode keeps a sleeping panel awake | loop.warnHeld | TestSleepHeldWarning | none | test |
| Display not found or out of reach | Link.connect, loop.result | TestNotFoundKept, TestRetry; e2e alert | Loop Drop, Converge | both |
| Link lost during an upload, one reconnect | Link.Send | TestLostLink, TestLostLinkTwice | none | test |
| Failed try can still show its frame (lost ack) | loop.send | TestSpecFailedTryThenRevert | Loop_lostack Converge | both |
| Another program holds the device lock | Link.connect | TestBusy, TestBusyKeepsState | none | test |
| Device lock folder fails | Link.connect | TestLockFolderFails | none | test |
| Another display answers | Link.connect | TestReconnectKeepsTheDisplay | none | test |
| Display says unclaimed but a key file exists | display.refused | TestRefused | none | test |
| Failed connect pins an address (open or config read) | Link.connect | TestNoPinOnFailedConnect | none | test |
| First connect finds a display with no key file while other keys exist | Link.connect | TestFirstConnectKeyRule | none | test |
| Device config bad or has no display | Link.connect | TestConfigErrorFreesLock | none | test |
| Reported size out of range | Link.connect, Size.valid | TestSizeBad, FuzzLoadSize | none | test |
| Display size changes (ErrSize, resend) | loop.resend | TestSizeChange, TestSizeChanged, TestSizeChangedHeld | Loop SizeOK, SizeKnown | both |
| Display is not monochrome | display.Prepare | TestNotMonoStopsTheViews, TestNotMonoInRun, TestColourNotCached | none | test |
| display.json missing or bad | display.LoadSize | TestSizeFile, FuzzLoadSize | none | test |
| display.json cannot be saved (error ignored) | Link.connect, display.SaveSize | none | none | gap |
| BLE scan does not stop | Link.stopScan | TestStopScanHung | none | test |
| Scan ends with an error | Link.listen | TestScanEnds | none | test |
| Silent display for 3 min | Link.Poll, loop.poll | TestPollSilentDisplay, TestSilentDisplayStatus | none | test |
| Cached BlueZ advert | Link.listen | TestScanSkipsCached, TestCachedAdvertIsNoBaseline | Buttons PressActs, NoPhantom | both |
| Held link stale or ReadMSD fails | Link.Poll, Link.Send | TestHeldPoll, TestHeld | none | test |
| No button baseline after a failed read | Link.Poll | TestPollReadsAgain | none | test |
| Mode change between held and per_update keeps the link | Link.Send, Link.Poll | TestHeldToPerUpdate, TestPerUpdateToHeld | none | test |
| Link of a per_update send or an early connect stays open | Link.Poll | TestPerUpdate, TestWarmWithNoSend, TestLinkProp | none | test |
| Press lost at the close of a per_update link | Link.Poll, Link.Send, Link.fresh | TestPerUpdateReadsBeforeClose, TestSleepClosesInSend, TestChirpReadsOpenLink | none | test |
| Early connect with no fresh report, to a panel that sleeps, or over a held link | Link.Warm | TestWarmDoesNothing | none | test |
| Early connect fails | Link.Warm, loop.warm | TestWarmFails, TestWarmFailure | none | test |
| Early link closes before the frame that needs it | Link.Warm, loop.warm, Run | TestEarlyLinkAfterAnswer, TestWarmWithNoSend, TestWarmBeforePoll | none | test |
| Quit during a connect takes longer than StopWait | Link.connect, loop.warm | TestQuitInEarlyConnect | none | test |
| Early link drops before its frame | Link.Poll, Link.Send | TestWarmLinkDrops | none | test |
| Early connect finds a new size | Link.Warm | TestWarmNewSize | none | test |
| Early connect reads the scan report while the scan writes it | Link.reported | TestWarmDuringScan (race detector) | none | test |
| Battery reading or stage times lost, given twice or stale | Link.Send, Link.connect, Link.release | TestWarm, TestWarmWithNoSend, TestStages, TestStagesOpenLink, TestSendLogsStages | none | test |
| Display restarts (reboot flag), also when a connect with no frame takes the flag | loop.buttons, loop.poll, Link.connect | TestRebootAdvertSendsBoard, TestRebootSeenByConnect, TestRestartBeforeEarlyConnect, TestRebooted, TestRebootedKept | Loop Restart, TakeReboot | both |
| Display refuses a chirp or a volume | Link.buzz, Link.SetVolume, loop.result | TestChirpRefused, TestSetVolumeNoBuzzer, TestHookRefused | none | test |
| Chirp fails | Link.Send, loop.send | TestFailedChirpGoesAgain, TestAnswerAfterFailedChirp, TestChirpNoDisplay | none | test |
| Volume write, or a display with no buzzer | Link.SetVolume, loop.command | TestSetVolume, TestSetVolumeNoBuzzer, TestHookChirpVolume | none | test |
| Volume config write or restart fails | Link.SetVolume | TestSetVolumeLostAnswer (display side; the loop sends the next frame only when the board changes) | none | test |
| Upload hangs at a quit (the library ignores ctx) | serve, app.Run | TestServeGivesUp, TestRunStopTimeout | none | test |
| Upload or connect hangs while the app runs | loop.send, Link.Send | none | none | gap |
| Address or name leaks in an error | display.Scrub | TestScrub, TestScrubForms, TestScrubHidesAll, FuzzScrub, TestScrubName, TestKeyFileAddress | none | test |
| Early connect fails or its link drops, and the frame is late | Link.Warm, loop.warm (design) | none | Link NeverLater, LateBound (Link_late and Link_urgent show the cases); Lean failed_late, failed_due | model |
| An open link closes just as an unexpected change comes | Link.Poll (design) | none | Link NeverLater (Link_close and Link_linger show the cases) | model |
| Early connect costs a try or stops the frame | loop.warm (design) | none | Link WarmNoTry, Converge | model |
| Early link is not there at the due time: one Warm for each due time, or an open link that closes first | loop.warm, Link.Warm (design) | none | Link Primed, NoReopen; Lean link_waits, extended_waits | model |
| Early link closes before its frame | Link.Warm (design) | none | Link NeverLater; Lean link_waits | model |
| Early connect to a sleeping panel, or a longer link | Link.Warm, Link.Send (design) | none | Link NoWarmAsleep | model |
| Link stays open with no send | Link.Poll (design) | none | Link NoIdleLink; Lean idle_unused, idle_next | model |
| Connect while the old link closes, or a close in a send | Link.release, Link.Poll (design) | none | Link OneLink, NoCutSend | model |
| Device lock stays held after a failed early connect | Link.Warm (design) | none | Link LockKept | model |
| Press while a link opens, is open or closes | Link.Poll, Link.listen | none | Link PressOnce, PressActs | model |
| Old board goes over an early link | loop.pass | none | Link Fresh (Link_fresh: a send with no open link misses a change in its connect, as before) | model |
| Pause counted from the start of a send | loop.send (design) | none | Link PauseKept | model |

## Send loop and timing

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| Two sends at once | loop.Run, watchdog.Watch | TestBusy, TestCrashWaitsForTheInstanceLock | Loop OneSender | both |
| Frames closer than the refresh gap | Policy.SendAt | TestSendAt, TestGapJoins, TestSendGapProp, TestSpecWalks | Loop GapKept; Lean gap_kept | both |
| Early connect at the wrong time, again after a failed one, in held mode, after a failed try or with no frame | loop.warm | TestWarmBeforeGapEnd, TestWarmBeforeHoldEnd, TestWarmHoldInGap, TestWarmFailure, TestNoWarm | none | test |
| Early connect delays an urgent frame, or ends after the due time | loop.warm | TestWarmUrgent | none | test |
| Urgent frame waits for the refresh gap | display.Urgent, loop.pass | TestUrgent, TestNeedsYouSkipsGap | Loop GapKept; Lean urgent_bound | both |
| Retry round, 3 tries, 10 s apart | display.Retry | TestRetry, TestRetrySpent, TestRetryAfterSlowSend, TestSpecWalks | Loop RetryBound, TriesApart | both |
| Failed round, then an urgent frame | loop.pass | TestUrgentAfterFailedRound, TestFailedTriesKeepGap | Loop TriesApart; Lean urgent_bound | both |
| Panel not found for many rounds: the wait grows to the tick time | loop.roundWait | TestNotFoundBacksOff, TestSpecWalks | Loop TriesApart (Round, Missed) | both |
| Spent round on a quiet board | loop.pass | TestSpecQuietBoardRetriesAfterRound | Loop Converge (Loop_noround shows the fault) | both |
| Waiting frame has no timer | loop.wake | TestSpecQuietBoardRetriesAfterRound, TestSpecWalks | Loop Prompt; Lean waits_has_wake | both |
| Same frame goes again | loop.pass, display.Same | TestSame, TestSameFrameLog, TestRevertInGap | Loop NoWaste | both |
| Revert drops a tick frame | loop.pass | TestTickInGap, TestTickWaitSurvivesRevert, TestTickWaitClearsOnSend | none | test |
| Change with no tuios event | loop.pass, loop.wake | TestChangeWithNoEvent, TestTuiosBackWithNoEvent | Loop Prompt, Converge | both |
| Sleep of the machine stops timers | views run.loop, Link.hear, Battery.Take | TestRunAfterSleep, TestRunClockStepBack (views only) | none | test |
| Wall clock step in the send loop (gap, tick, hold) | loop.pass, loop.wake | none | none | gap |
| Burst of events during a send | loop.Run | TestBurst, TestCommandsJoin, TestButtonsJoin | none | test |
| Overlay hold, open and close | agents.needsInput, loop.wake | TestNextHold, TestAnswerInHold, TestOverlay | Loop HoldKept, OverlayFollows | both |
| Chirp once for each wait, with a gap | Chirps.Decide | TestChirpGap, TestChirpProp, TestChirpUnknownStart | none | test |
| Full or partial refresh rule | Policy.Full, display.Changed | TestFull, TestChanged, TestFullInvalidates | none | test |
| Battery reading stale or in a voltage sag | Battery.Take, loop.advertBattery | TestTake, TestAdvertBattery, TestSendWithNoBatteryReading, TestChemistryNeedsAdvert | none | test |
| Command runs after a quit | loop.command | TestHookNoCommandAfterQuit | none | test |
| Panic on the loop goroutine or a view runner | loop.Run, views run.loop | TestCrashSendsOnceWithCrashTime (watchdog side), FuzzAnswer (contributions view) | Loop Crash, Ends | both |
| Send or stop frame to an asleep panel | Link.connect | TestSleepGate, TestSendStopAsleep | Loop NoSendAsleep | both |
| Asleep panel costs a try or ends a round | loop.send | TestSleepCountsNoTry, TestSpecWalks | Loop NoTryAsleep, RetryBound; Lean no_try_asleep, retry_bound | both |
| Frame waits for ever on a sleeping panel | loop.Run | TestSleepFrameWaits, TestSpecWalks | Loop Converge (WakePass) | both |
| False "not_found" for a sleeping panel | display.SilentAfter | TestSleepSilentLimit, TestSilentRule | Lean silent_covers, missed_window | both |

## Buttons

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| Phantom action from an old advert | Tracker.Feed | TestOldByteIsIgnored, TestStaleReplayAtScanStart, TestTwoStaleAdvertsInARow, TestProtocolOldPressByte, TestProtocolOldRelease | Buttons NoPhantom | both |
| Advert 5 or more publishes old (known limit) | Tracker.Feed | none (known limit) | Buttons_pt2mr_old NoPhantom (shows the fault) | model |
| Lost press | Tracker.Feed | TestCountJumpGivesEachPress, TestLiveScanReleasesOnly, TestProtocolFirstRelease | Buttons PressActs, ReleaseActs | both |
| Press before the start acts | Tracker.Feed | TestNoActionOnFirstReport, TestCachedAdvertIsNoBaseline | Buttons_pt2mr NoPhantom (Buttons_pt2m shows the fault) | both |
| Count wrap at 16 | Tracker.Feed | TestWakeGuardKeepsWrap | Buttons_pt2mr_14 PressActs; Buttons_pt2mr_wrap ReleaseActs (shows a lost press) | both |
| Count step of 5 to 15 | Tracker.Feed | TestStepLimit, TestCountJumpOverMaxGivesOne, TestUnknownButtonHighCount | Lean Buttons press_each, press_burst, press_old | both |
| Panel restart gives a duplicate action | Tracker.Feed | TestWakeZeroGivesNoAction, TestRebootThenStale, TestProtocolRestartNotSeen, TestProtocolRestartOnlyReadMSDSees | Buttons_pt2mr_restart NoPhantom (shows a known limit) | both |
| Deep sleep restarts the press counts | Tracker.Feed | TestWakeClickAfterHigherCount, TestWakeClickSeenByRelease, TestWakeZeroGivesNoAction, TestPropertyPressesAcrossSleeps, FuzzPressesAcrossSleeps | none | test |
| Contact bounce | Tracker.Feed | TestDebounceIsPerButton, TestDebounceEdge | none | test |
| Button bytes of the device config (two blocks, ladder) | Link.connect, Tracker.Feed | TestInputsTwoBytes, TestInputsLadder, TestButtonInputs | none | test |
| Tracker keeps the old baseline after an input change | Tracker.Feed | none | none | gap |
| Full report channel drops a report | Link.report | none | none | gap |
| Advert bytes that do not parse | Link.report | TestScanReports | none | test |
| Focus call fails | loop.press | TestGreenFocusFails, TestFocus | none | test |
| Focus target choice (empty, all focused, one pane) | buttons.GreenTarget | TestGreenTarget | none | test |
| Page number after a change or a timeout | loop.paged, agents.Page | TestGreenPages, TestPage, TestPageProp | none | test |
| View buttons with one view | loop.switchView | TestButtonOneView, TestButtonViews | none | test |
| View switch before the loop read a new config | loop.switchView, loop.readConfig | TestSwitchAfterConfig, TestSwitchConfigMissing | none | test |
| Fetch now before the loop read a new config | loop.command | TestFetchAfterConfig | none | test |

## tuios agents

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| tuios does not run | agents.dial, loop.pass, loop.content | TestNoDaemon, TestTuiosDown | none | test |
| tuios stops during a data view or the mashup | loop.pass, loop.content | TestDataViewTuiosDown, TestDataViewLosesTuiosInOverlay, TestMashupTuiosDown | none | test |
| Silent daemon | agents.call | TestSilentDaemonTimesOut | none | test |
| Error reply, bad JSON, line over 4 MiB, no agents field | agents.call, agents.readReply, agents.readLine, agents.List | TestListRefuses, TestWatchBadReply | none | test |
| Event stream ends, resume, gap, refused resume | agents.Watch, agents.Triggers | TestWatchResume, TestWatchGap, TestWatchRefused, TestTriggers | none | test |
| Cancel during dial or read | agents.Watch | TestWatchCancel, TestWatchCancelDuringDial | none | test |
| Shared, foreign or missing socket folder | agents.privateDir | TestDialRefusesSharedFolder, TestDialFolderProp, TestPrivateDirMissing | none | test |
| Socket path from a bad TUIOS_SERVER | agents.socketPath, agents.validServer | TestSocketPath, TestValidServerEdges | none | test |
| Root cycle or orphan child | agents.Build, agents.rootOf | TestOrphanChildIsTopLevel, TestBuildLongChain, FuzzBuild, TestBuildProp | none | test |
| Unknown state or unknown start time | agents.WordOf, agents.Build | TestUnknownState, TestUnknownTime, TestChirpUnknownStart | none | test |
| More agents than the board holds | agents.fit, agents.Page | TestFitProp, TestFitPanes, TestFoldCounts | none | test |
| Secret or home path in a pane name or command | agents.Mask, loop.logOverlay | TestMaskTable, FuzzMaskSecret, TestNameMasked, TestEventLog | none | test |

## Board frame

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| Hostile text (emoji, Arabic, long, controls) | board.Fit, board.wrap2, board.shape | FuzzFitCut, FuzzShape, FuzzWrap2, TestLabelProp, FuzzParseMessage | none | test |
| Cut text loses its start or end | board.Fit, board.fitMiddle | FuzzFitCut | none | test |
| Two pane rows show one label, or a label shows no ink | board.labelOf | TestLabelCollision, TestLabelDrawsNothing, TestLabelProp | none | test |
| Title bar word differs from the row of its pane | board.instance, agents.BoardWord | TestInstance | none | test |
| Part out of its box on some panel size | board.Paint, board.PaintOverlay | TestPaintPropClears, TestPaintPropMargin, TestOverlayPropInBox | none | test |

## Views and fetches

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| gh missing, no login, rate limit, offline | views.GHFailure | TestGHFailure, TestFailureStates | none | test |
| gh found in a folder that another user can write (Windows drive root) | views.GHPath | TestBrewDirs | none | test |
| gh hangs | views.RunGH | TestRunGHHang | none | test |
| View fetch hangs past fetchWait (2 min) | views run.loop | none | none | gap |
| Rate reset time far in the future | views.ResetBy | TestResetBy | none | test |
| Bad or partial GraphQL body | contrib parse, repos View.Fetch | TestBadBodyKeepsData, TestGraphQLError, TestBadAnswerKeepsData | none | test |
| First fetch fails | View.Bar (contrib, repos) | TestFirstFetchFails | none | test |
| No data yet for the view | loop.content | TestDataViewWaitsForFetch, TestOverlayBeforeFirstFetch, TestSendNowViewNotReady | none | test |
| Fetch loop spins | views run.loop | TestRunNoSpin, TestScheduleProp | none | test |
| Config edit restarts a fetch or loses data | Set.Sync, View.Carry | TestSyncStopsAndRemakes, TestSyncProp, TestEditFetchesOnlyNewSymbols, TestRemadeViewDoesNotHoldFrames, TestRemakeWaitsForOldFetch, TestEditKeepsRetry | none | test |
| Restart, Sync and View race between goroutines | views.Set | TestRestart, TestSyncMashup (CI runs go test -race) | none | test |
| Stock key missing, wrong, wide mode, too long | stocks.LoadKey | TestKeyMissingAndWrong, TestWideMode, TestLoadKeyModes, TestLoadKeyLimit | none | test |
| Alpha Vantage rate, day or premium limit | stocks.limitKind | TestRateLimitKeepsData, TestLimitKinds, TestBurstLimitRetriesSoon, TestRequestGap, FuzzStockParse | none | test |
| Offline, HTTP error, bad body | View.get, stocks.parse | TestOfflineKeepsDataAndHidesKey, TestServerErrorIsOffline, TestBadBodyIsFailure | none | test |
| Price source redirects the request that holds the key | stocks client CheckRedirect | TestRedirectKeepsKeyHome | none | test |
| "Fetch now" or a restart spends the free key day limit | View.count | TestDayQuota | none | test |
| Unknown symbol, other symbol, bad close | stocks.parse | TestUnknownTicker, TestOtherSymbolRefused, TestParseRefusesBadCloses, FuzzStockPrice | none | test |
| Cancel cuts off a fetch | View.Fetch | TestCancelKeepsFetchedAnswers, TestCancelAfterLastAnswer | none | test |
| Bad or large stocks cache file | View.load | TestLoadLimits, TestCacheKeepsDataOverRestart | none | test |
| Stocks cache write fails (error ignored) | View.save | none | none | gap |
| Weekend, early US answer, fetch time | usClosedSince, View.early, View.slot, View.Next | TestUSWeekendSkip, TestFetchJustAfterClose, TestSlot, TestSchedule | none | test |
| US exchange holiday, or no zone data | usClosedSince | none | none | gap |
| Midnight and the contribution date | View.Next (contrib) | TestNextFetchAtMidnight | none | test |
| Key or URL in a log | View.get, agents.Triggers, agents.Mask | TestOfflineKeepsDataAndHidesKey, TestRunFetchError, TestTriggersMasksError | none | test |

## Config file

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| Bad JSON, unknown field, bad value, trailing data | config.Parse | TestParseInvalid, TestRangeEdges, FuzzConfigParse, TestParseViewsInvalid | none | test |
| Config file of a newer stillboard, with unknown, changed or refused fields | config.Parse, knownViews | TestNewerVersion, TestNewerFileLosesOnlyTheChangedField, TestNewerConfigReadOnly | none | test |
| New or renamed field with no higher version | config.Version | TestNewFieldRaisesVersion | none | test |
| Bad hand edit while the app runs | File.Get | TestFileGetBadKeepsGood, TestConfigInvalid, TestFileProp | none | test |
| File missing once (editor rename) or deleted, also after Stale | File.Get, File.Stale | TestFileGet, TestFileProp | none | test |
| File unreadable or stat error | File.Get | TestFileGetReadErrorRetried, TestFileGetStatErrorOnce | none | test |
| Same size edit in one mod time tick (`stillboard run` keeps this limit) | File.Get, Service.watch | TestWatch (app only) | none | test |
| Write fails or leaves a half file | config.WriteFile | TestWriteFile, TestWriteFileFailedRename | none | test |
| Config is a symlink | config.WriteFile | TestSaveConfigSymlink | none | test |
| Save over a bad or unreadable file | Service.save, Service.ConfigError | TestSaveRefusesBadFile, TestSaveKeepsUnreadableFile, TestConfigError | none | test |
| Save from an old read (hand edit between) | Service.SaveConfig | TestSaveConfigStale, TestSaveConfigRefusesOldRead; e2e change a setting step 4 | none | test |
| External edit between the revision check and the rename | Service.SaveConfig | none | none | gap |
| Stock key with bad characters, or removed | Service.SetStockKey | TestStockKey | none | test |

## Settings window

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| First calls fail or are slow | main.ts (top level) | e2e start steps 2 and 3 | none | test |
| Bad value in a field | save, refuse | e2e change a setting step 2 | none | test |
| Error of a bad value stays after a good value | accept, put, gapShow | e2e change a setting steps 4 and 10 | none | test |
| Change of the wait unit changes the stored wait | gapShow | e2e change a setting step 5 | Lean gap_round_trip, whole_minutes | both |
| Save fails (read-only file), Retry fails again | save, mark | e2e a failed save step 1 | Settings HonestMark | both |
| Good result takes the error and Retry of another control away | mark | e2e a failed save step 1 | none | test |
| Retry saves the wait in the unit of now | gapIn handler | e2e a failed save step 6 | none | test |
| Last view turned off: the window does not show what Go keeps | write | e2e a failed save step 5; e2e edit a list step 1 | none | test |
| Later change lost after a failed save | queue, write | e2e a failed save steps 2 and 3; e2e edit a list step 3 | Settings HonestMark | both |
| "file changed" stops the save after 3 retries | write | none | none | gap |
| Bad settings file at start, then a good save | startSettings, save | e2e change a setting step 8 | none | test |
| Bad hand edit while the window runs shows no error | settingsStatus, fileError | e2e change a setting step 8 | none | test |
| Hand edit with the focus on a checkbox or a slider | settingsStatus | e2e change a setting step 6 | Settings SettingsConverge | both |
| Hand edit with the focus on a typed field | settingsStatus, fill | none | Settings SettingsConverge | model |
| Hand edit that changes no loop status | Service.watch, Service.publish | TestWatch; run case themeedit (e521886, cb24069) | Settings SettingsConverge | both |
| Hand edit or view change during a drag or a move menu | renderViews, sortable, held | e2e edit a list step 4 (c06d8c2) | Settings DropKept | both |
| Ticker reorder drops a ticker from a hand edit | sortable, tickerEdit, byKeys | e2e edit a list step 2 (4301ede) | Settings NoLostItem; Lean byKeys_perm, byKeys_unnamed_last, byKeys_unnamed_keep | both |
| Move loses, doubles or misplaces a row | sortable | e2e edit a list step 2 | Lean move_perm, move_lands, move_length | both |
| Move menu, drag or Escape does not work | sortable, menu | e2e edit a list step 2 | none | test |
| Two moves before the first save ends | save, sortable | e2e edit a list step 3 (no order check) | none | test |
| Focus lost after a row is removed or drawn again | keyed, renderTickers | e2e edit a list steps 2 and 3 | none | test |
| Bad or duplicate ticker | addTicker | e2e edit a list step 2 | none | test |
| Seventh ticker | addTicker, config.Parse | TestParseViewsInvalid (not the window check) | none | test |
| Mashup pick does not swap the two quadrants | settings.ts mashup select | e2e edit a list step 1 | Lean quad_shows, quad_nodup | both |
| Show press gives no feedback, or never ends | renderViews | e2e edit a list step 1 | none | test |
| Show view call fails | renderViews | e2e change a setting step 8 | none | test |
| Volume change with no Cancel or with a hidden cost | volume, volCost, applyVolume | e2e apply a volume steps 1 and 3 | none | test |
| Display refuses a volume: no error, or no new Apply | applyVolume | e2e apply a volume step 2 (fake) | Settings VolumeTruth | both |
| Failed volume apply keeps the new volume in the file | Service.ApplyVolume, applyVolume | e2e apply a volume step 2 (ab4f4be) | Settings VolumeTruth | both |
| Volume apply with no answer for 100 s | applyVolume | e2e apply a volume step 4 | Settings VolumeTruth | both |
| Cancel while the display takes a volume | #vol-cancel handler | e2e apply a volume step 2 | none | test |
| Result in a hidden pane and a status message of one turn: one is lost | dom.ts say, mark | e2e apply a volume step 6 | none | test |
| Command queue full | Service.queue, Service.ApplyVolume | TestApplyVolumeFullQueue, TestCommands | none | test |
| Press that the loop never takes | main.ts act | e2e send now | none | test |
| Command call rejects | main.ts act, fetchBtn handler | e2e send now, e2e change a setting step 8 | none | test |
| Quit call rejects, or a long stop | main.ts #quit handler | none | none | gap |
| Display not found: buttons stay open, or focus is lost | alertBox, buttons | e2e alert | none | test |
| Send that waited goes out later, and a screen reader says nothing | main.ts finish, onStatus | e2e alert step 8 | none | test |
| Stock key shows, goes with one press, or asks two questions | setKey, #key-clear handler | e2e stock key | none | test |
| Fetch now that asks nothing (no key, no ticker, Stocks off), or many presses | fetchLock, asked | e2e stock key | none | test |
| Preview call fails, or a late answer wins | preview.ts draw | none | none | gap |
| Address shows with no press | eye handler | e2e eye button | none | test |
| Late address answer comes after hide | eye handler, hideAddr | none | none | gap |
| Open at login fails | settings.ts login handler | e2e a failed save step 1 | none | test |
| Clipboard fails | settings.ts #copy handler | none | none | gap |
| Search hides the wrong options, or a tab shows the wrong pane | startSections | e2e find a setting | none | test |
| Tab goes up the page, or another part hides the focus | index.html, app.css | e2e Tab | none | test |
| Layout cuts a label or scrolls sideways | app.css | e2e layout; frontend/test/layout.ts (manual) | none | test |
| Status event before the first status | main.ts (early) | none | none | gap |

## App start, quit, watchdog

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| Second instance | app.Run, lock.Try | TestRunSecondStartShowsWindow, TestRunSecondInstance, TestRunLockBusy | none | test |
| Second start while the app stops | app.Run | TestRunSecondStartWhileStopping | none | test |
| Watchdog holds the instance lock at an app start | app.tryLock | TestTryLock, TestRunStartAfterCrash | none | test |
| Lock across processes, double release | lock.Try | TestTryAcrossProcesses, TestReleaseTwice | none | test |
| "stillboard run" while the lock is held (no wait) | run (cmd/stillboard) | TestRunSecondInstance | none | test |
| Stop frame fails at a quit | loop.stopAt | TestQuitTriesAgain, TestQuitSizeChange | Loop StopOnce, StopShown, Ends | both |
| Quit waits 40 s with no display, a panel not found or no Bluetooth (off, blocked, no adapter, no permission) | loop.retryStop, display.NoBluetooth | TestQuitTriesOnce | Loop StopQuick (no frame sent only) | both |
| Stop send hangs at a quit | serve, app.Run | TestServeGivesUp, TestRunStopTimeout | none | test |
| Signals: TERM, INT, HUP twice, nohup, PIPE | serve, quitOnHangup | TestServeTwoHangups, TestSignalSequences, TestRunNohup, TestRunBrokenStderr, TestSignalsNohup | none | test |
| Crash or kill | watchdog.Watch | TestCrashSendsOnceWithCrashTime, TestStartChildHandlesAClosedPipe | Loop WatchdogTry, StopShown | both |
| Watchdog: lock busy, lock error, send fails | watchdog.Watch | TestCrashWaitsForTheInstanceLock, TestCrashGivesUpWhenTheLockStaysBusy, TestCrashStopsOnLockError, TestCrashTriesUntilWait | Loop Ends | both |
| Watchdog send hangs | watchdog.realDeps | TestHungSendEnds | none | test |
| Watchdog gets Ctrl-C or HUP | watchdog.Main | TestChildLivesThroughSignals | none | test |
| Watchdog child does not start | watchdog.Start | none | none | gap |
| Kill of the whole cgroup (documented limit) | watchdog (package) | none | none | gap |
| Power loss or suspend: the panel keeps an old frame | no code | none | none | gap |
| Loop ends with an error | Service.fail | TestRunCases loopdead | none | test |
| Quit before the window is ready, or session end | app.Run OnBeforeQuit | none | none | gap |
| Log file does not open, or is too large | watchdog.OpenLog | TestOpenLogStartsAgainWhenBig, TestOpenLogStartsAgainWhileOpen (not the open failure) | none | test |

## Packaging and platform

| Failure point | Code place | Test | Model | Status |
|---|---|---|---|---|
| WebKitGTK sandbox blocked | app.sandboxProblem | TestSandboxProblem, TestRunSandboxDialog | none | test |
| Page process ends | OnRenderProcessGone | TestRunCases pagecrash | none | test |
| Navigation or window.open off the origin | app.sameOrigin | TestSameOrigin, FuzzSameOrigin, TestRunCases navigate | none | test |
| CSP violation | index.html | e2e start step 1 | none | test |
| Tray fails (desktop with no tray) | mygo.NewTray | none | none | gap |
| Tray shows an old state, or flickers at each try | app.trayState | TestTrayState, TestHookCountsWithNoDisplay, TestHookCountsWhileTuiosDown, TestRunCases trayneeds | none | test |
| Folder and crash log modes | app.private | TestPrivate, TestPrivateProp, TestRunFolders | none | test |
| XDG_RUNTIME_DIR not set | app.runtimeDir | TestRuntimeDir | none | test |
| AppImage child path | watchdog.childPath | TestChildPath | none | test |
| Windows lock and file modes | lock.Try, stocks.wideMode | CI Windows run of the lock and stocks tests | none | test |
| Short PATH for gh on macOS | views.GHPath | TestLookGH | none | test |
| Packaged binary differs or does not start | release.yml, scripts/verify | release verify jobs; TestRenderFixtureGolden | none | test |
| Packaged binary cannot send to real hardware | scripts/hil-check.sh | release.yml hardware job (tag push only) | none | test |
| Bindings mygo.ts out of date | ci.yml | CI bindings check | none | test |
| Icon files older than their generator | icons/gen_app.go | TestFilesFresh | none | test |
| render: bad flags or bad agents file | render (cmd/stillboard) | TestRenderArgs, TestRenderBadFixture, TestRenderNoTuios | none | test |

## Gaps

Each line gives a check that fits a `gap` or `model` row.

### BLE, loop and buttons

- display.json save error: a Go test with a folder that refuses writes. The code ignores this error on purpose.
- Hang while the app runs: a TLA+ action in `Loop` for a send that never ends. The one loop goroutine stops.
- Wall clock step in the loop: a Go test with `synctest` and a stepped clock. Only the view runners have this test.
- Old baseline after an input change: a Go test that changes `Tracker.Inputs` between reports.
  Current tests use one set.
- Full report channel: a Go test of `Link.report` with a full channel. `docs/spec/loop.md` states this rule.

### Views and config

- Fetch past fetchWait: a Go test with a fetch that waits for its ctx. A hung view holds its first frame.
- Cache write fails: a Go test with a cache path that refuses writes. The data must stay on the display.
- Holiday or no zone data: a Go test with `newYork` set to nil. A holiday stays a known limit.
- Edit between check and rename: a TLA+ rule in `Settings`. Only a model can try each order.

### Settings window

- Retry limit of "file changed": an e2e step that changes the file at each read. The mark must show "Not saved".
- Hand edit in a typed field: an e2e step in "change a setting". The field must keep the typed text.
- Quit call rejects: an e2e step with a fake `Quit` that fails. The button must work again.
- Preview late answer: an e2e step with a slow fake `Preview`. The newest frame must stay.
- Late address answer: an e2e step with a slow fake `Address`. A hidden address must stay hidden.
- Clipboard fails: an e2e step that denies the clipboard. The button must say "Could not copy".
- Early status event: an e2e step with `?startms` and a status before the first answer. The newer status must win.

### App and platform

- Watchdog child does not start: a Go test of `watchdog.Start` with an `APPIMAGE` that does not exist.
  The app must run on.
- Kill of the cgroup: no check fits. The kill also stops the watchdog. The package doc states this limit.
- Power loss or suspend: no automatic check fits. The panel keeps its image with no power.
- Early quit or session end: a `TestRunCases` case. The stop frame path differs at session end.
- Tray fails: a `TestRunCases` case with a fake tray error. The window must still open.
