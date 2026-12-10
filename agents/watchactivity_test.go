package agents

import (
	"strconv"
	"testing"
)

// Only the subagent start and stop entries of agent-activity call fn: each kind is counted on its own.
func TestWatchActivityKinds(t *testing.T) {
	act := func(seq, kind string) string {
		return `{"seq":` + seq + `,"type":"agent-activity","session":"s","window":"w","boot_id":"b1","entry":{"kind":"` + kind + `"}}`
	}
	for _, tc := range []struct {
		kinds []string
		want  int // fn calls, with the live call
	}{
		{[]string{"subagent_start", "tool", "tool"}, 2},
		{[]string{"subagent_stop", "prompt", "tool"}, 2},
		{[]string{"tool", "prompt"}, 1},
	} {
		lines := []string{ack}
		for i, k := range tc.kinds {
			lines = append(lines, act(strconv.Itoa(119+i), k))
		}
		path, _ := streamServer(t, lines, false)
		n := 0
		Watch(t.Context(), path, Cursor{}, func() { n++ })
		if n != tc.want {
			t.Errorf("%v: %d calls, want %d", tc.kinds, n, tc.want)
		}
	}
}
