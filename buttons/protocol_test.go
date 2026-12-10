package buttons

import "testing"

// These tests replay the TLC counterexamples of spec/tla/Buttons.tla (see docs/spec/loop.md). Pairs of them get the
// same bytes and want opposite answers: no rule on the bytes alone passes both. The skipped ones fail with the code
// now; each names the firmware fact that a fix needs.

// freshness is the firmware fact that the tests of an old byte need.
const freshness = "needs firmware fact: an advert never holds older data than a report that stillboard already " +
	"read (or each report carries a build counter that orders them); the live panel keeps an old advert for up " +
	"to 60 s after a link closes (2690f9e)"

// Buttons_restart.cfg: green is down at the start, the release is the baseline, the panel restarts and its raw 0
// is lost, then a new green press has the same count. It must act. Its bytes are the same as in
// TestProtocolOldPressByte, which must not act.
func TestProtocolRestartNotSeen(t *testing.T) {
	t.Skip(freshness + "; and the reboot flag (status bit 1) on in each report from a restart to the next connect " +
		"(2.27.1 main.cpp:258-264, 614), so a tracker can clear its counts (rule rf, Buttons_rf.cfg)")
	run(t, &Tracker{}, []step{
		{Link, b(0, 1, false), 0, nil}, // baseline
		{Advert, b(0, 1, true), 5000, []Action{Green}},
	})
}

// The mirror of TestProtocolRestartNotSeen: the second byte is a late advert of the press before the baseline.
func TestProtocolOldPressByte(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Link, b(0, 1, false), 0, nil},     // baseline
		{Advert, b(0, 1, true), 5000, nil}, // an old advert: no press
	})
}

// Buttons_stale.cfg: an old advert of prev view is the baseline; green is down since before the start. The press
// is from before the start, so it must not act.
func TestProtocolOldBaseline(t *testing.T) {
	t.Skip(freshness)
	run(t, &Tracker{}, []step{
		{Advert, b(2, 14, false), 0, nil},  // an old advert is the baseline
		{Advert, b(0, 1, true), 1000, nil}, // the press from before the start
	})
}

// Buttons_db6c5f5.cfg: the phantom press of db6c5f5, reverted in 2690f9e. An old advert holds a release of prev
// view from before the start. The code gives no action, and must keep it so.
func TestProtocolOldRelease(t *testing.T) {
	run(t, &Tracker{}, []step{
		{Link, b(0, 1, true), 0, nil},        // baseline
		{Advert, b(2, 14, false), 1000, nil}, // an old advert: the first report of id 2
	})
}

// Buttons_release.cfg: a prev view press after the start that the tracker sees only by its release. The goal of
// db6c5f5: it must act. Its bytes have the same shape as in TestProtocolOldRelease, which must not act.
func TestProtocolFirstRelease(t *testing.T) {
	t.Skip(freshness)
	run(t, &Tracker{}, []step{
		{Advert, 0, 0, nil}, // the panel since its start: no press yet
		{Advert, b(2, 1, false), 5000, []Action{PrevView}},
	})
}
