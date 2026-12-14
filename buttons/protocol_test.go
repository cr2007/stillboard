package buttons

import "testing"

// These tests replay the TLC counterexamples of spec/tla/Buttons.tla (see docs/spec/loop.md). The configs that they
// name are of retired rules; git history keeps them. Pairs of them get the same button bytes and want opposite answers:
// no rule on the button byte alone passes both. The loop counter and the reboot flag of each report tell them apart.
// The baseline is the first report that comes twice. An advert 5 or more publishes old that the tracker never saw stays
// a known limit of the 4-bit loop counter.

// Buttons_restart.cfg: green is down at the start, the release is the baseline, the panel restarts and its raw 0
// is lost, then a new green press has the same count. It must act. The firmware sets the reboot flag in each report
// from a restart to the next connect (2.27.1 main.cpp:258-264, 614), and the loop counter starts again.
func TestProtocolRestartNotSeen(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 6, false, b(0, 1, false), nil}, // baseline
		{Link, 6, false, b(0, 1, false), nil}, // baseline
		{Advert, 0, true, b(0, 1, true), []Action{Green}},
	})
}

// The mirror of TestProtocolRestartNotSeen: the second byte is a late advert of the press before the baseline.
// Its loop counter is behind.
func TestProtocolOldPressByte(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 6, false, b(0, 1, false), nil},  // baseline
		{Link, 6, false, b(0, 1, false), nil},  // baseline
		{Advert, 5, false, b(0, 1, true), nil}, // an old advert: no press
	})
}

// Buttons_stale.cfg: an old advert of prev view comes first; green is down since before the start. The press is
// from before the start, so it must not act. A cached first report is no baseline: the baseline comes twice.
func TestProtocolOldBaseline(t *testing.T) {
	runLoops(t, []stepLoop{
		{Advert, 2, false, b(2, 14, false), nil}, // an old advert
		{Advert, 6, false, b(0, 1, true), nil},   // the press from before the start
		{Advert, 6, false, b(0, 1, true), nil},   // it comes again: the baseline
		{Advert, 7, false, b(0, 1, false), nil},
	})
}

// Buttons_db6c5f5.cfg: the phantom press of db6c5f5, reverted in 2690f9e. An old advert holds a release of prev
// view from before the start. It gives no action, because its loop counter is behind.
func TestProtocolOldRelease(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 6, false, b(0, 1, true), nil},     // baseline
		{Link, 6, false, b(0, 1, true), nil},     // baseline
		{Advert, 3, false, b(2, 14, false), nil}, // an old advert: the first report of id 2
	})
}

// Buttons_live.cfg (ReleaseActs): a prev view press after the start that the tracker sees only by its release.
// The goal of db6c5f5: it must act. Its bytes have the same shape as in TestProtocolOldRelease, which must not act.
func TestProtocolFirstRelease(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 0, false, 0, nil}, // the panel since its start: no press yet
		{Link, 0, false, 0, nil}, // the panel since its start: no press yet
		{Advert, 1, false, b(2, 1, false), []Action{PrevView}},
	})
}

// Buttons_ptr_old.cfg: an advert 5 publishes old is not stale by the 4-bit loop counter. A link of 14 to 26 s with
// presses can pass 5 publishes.
func TestProtocolAdvertFivePublishesOld(t *testing.T) {
	t.Skip("needs firmware fact: an advert never older than 4 publishes, or a wider loop counter; the library " +
		"drops a replay of one of its last 8 reports, but not of a report that it never saw")
	runLoops(t, []stepLoop{
		{Link, 6, false, b(0, 1, false), nil},
		{Link, 6, false, b(0, 1, false), nil},
		{Advert, 1, false, b(0, 1, true), nil}, // 5 publishes old
	})
}

// Buttons_ptr_restart.cfg: a restart that only ReadMSD sees (the connect clears the reboot flag) gives raw 0. The
// library reads raw 0 as a restart: the counts become unknown, and it counts no press.
func TestProtocolRestartOnlyReadMSDSees(t *testing.T) {
	runLoops(t, []stepLoop{
		{Link, 6, false, b(1, 3, false), nil},
		{Link, 6, false, b(1, 3, false), nil},
		{Link, 0, false, 0, nil}, // after a restart: no press
		{Advert, 1, false, b(2, 1, false), []Action{PrevView}},
	})
}
