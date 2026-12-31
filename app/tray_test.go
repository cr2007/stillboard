package app

import (
	"slices"
	"testing"

	"github.com/cr2007/stillboard/agents"
	"github.com/cr2007/stillboard/loop"
)

// TestTrayState gives the tray a row of statuses and checks each state that it shows: the order of the states, no
// flicker at a try, and no call when the state stays.
func TestTrayState(t *testing.T) {
	st := func(link string, needs, working int) loop.Status {
		s := loop.Status{Link: link}
		s.Counts[agents.NeedsYou], s.Counts[agents.Working] = needs, working
		return s
	}
	for _, tc := range []struct {
		name string
		in   []loop.Status
		want []string // the calls of set; the tray starts with "done"
	}{
		{"quiet", []loop.Status{st("idle", 0, 0), st("connected", 0, 0)}, nil},
		{"work", []loop.Status{st("connected", 0, 1), st("connected", 0, 3), st("connected", 0, 0)}, []string{"working", "done"}},
		{"an agent that needs you wins over work", []loop.Status{st("connected", 1, 2)}, []string{"needs"}},
		{"no display wins over work", []loop.Status{st("failed", 0, 2)}, []string{"nodisplay"}},
		{"an agent that needs you wins over no display", []loop.Status{st("not_found", 0, 1), st("not_found", 1, 1), st("not_found", 0, 1)},
			[]string{"nodisplay", "needs", "nodisplay"}},
		{"a try does not flicker", []loop.Status{st("not_found", 0, 1), st("connecting", 0, 1), st("failed", 0, 1), st("connecting", 0, 1),
			st("not_found", 0, 1), st("connecting", 0, 1), st("connected", 0, 1)}, []string{"nodisplay", "working"}},
		{"the first try is no loss", []loop.Status{st("idle", 0, 1), st("connecting", 0, 1)}, []string{"working"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			tray := &trayState{shown: "done", set: func(state string) { got = append(got, state) }}
			for _, s := range tc.in {
				tray.update(s)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("shown %q, want %q", got, tc.want)
			}
		})
	}
}
