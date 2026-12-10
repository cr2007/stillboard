package board

import (
	"testing"

	"github.com/cr2007/go-opendisplay/screen"
	"github.com/cr2007/stillboard/agents"
	"pgregory.net/rapid"
)

// Class: a label that draws nothing or that two rows share (see docs/bug-classes.md).
// Rule: on any board, each row shows a label with ink in its font, and two pane rows never show the same label.

func TestLabelProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		list := genAgents(t)
		for i := range list { // folders that collide, in scripts that the fonts may not have
			list[i].Cwd = "/" + rapid.SampledFrom([]string{"work", "other"}).Draw(t, "parent") + "/" +
				rapid.SampledFrom([]string{"", "x", "y", "สวัสดี"}).Draw(t, "folder")
		}
		m := agents.Build(list, now)
		for _, st := range []screen.Style{titleBase, bold21, text16, titleBarText} {
			seen := map[string]string{}
			shown, _, _ := agents.Page(m.Rows, 64, 0) // with their subagent rows
			for _, r := range shown {
				l := labelOf(m, r.Agent, st)
				if !draws(st, l) {
					t.Fatalf("%q in %q: label %q draws nothing", r.Agent.Name, r.Agent.Cwd, l)
				}
				if r.Agent.Sub { // subagent rows may share a label
					continue
				}
				if w, ok := seen[l]; ok {
					t.Fatalf("windows %s and %s both show %q", w, r.Agent.Window, l)
				}
				seen[l] = r.Agent.Window
			}
		}
	})
}

// TestLabelPropExamples holds the inputs of the fix commits: scripts that the fonts lack, over one folder name.
func TestLabelPropExamples(t *testing.T) {
	for _, names := range [][2]string{{"สวัสดี", "שלום"}, {"   ", "\u3164"}, {"\U0001F1E6", "x"}} {
		as := []agents.Agent{{Window: "11111111-a", Name: names[0], State: "working", Cwd: "/work/x"},
			{Window: "22222222-b", Name: names[1], State: "working", Cwd: "/other/x"}}
		m := agents.Build(as, now)
		if a, b := labelOf(m, as[0], titleBase), labelOf(m, as[1], titleBase); a == b || !draws(titleBase, a) || !draws(titleBase, b) {
			t.Errorf("names %q: labels %q and %q", names, a, b)
		}
	}
}
