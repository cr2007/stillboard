package agents

import (
	"fmt"
	"reflect"
	"testing"

	"pgregory.net/rapid"
)

// Class: an agent tree that depends on the order of the tuios list (see docs/bug-classes.md).
// Rule: Build gives the same model for any order of the same agents, and a subagent row stands under the pane that
// owns it.

// genList draws tuios agents with unique windows, any states and times, and roots that point to other windows.
func genList(t *rapid.T) []Agent {
	n := rapid.IntRange(0, 10).Draw(t, "n")
	list := make([]Agent, n)
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	order = rapid.Permutation(order).Draw(t, "times") // known times are unique: tuios gives nanoseconds
	for i := range list {
		list[i] = Agent{Window: fmt.Sprintf("w%d", i), Name: rapid.SampledFrom([]string{"a", "b", "claude"}).Draw(t, "name"),
			State:          rapid.SampledFrom([]string{"needs_input", "needs_input", "errored", "limit_reached", "done", "working", "idle"}).Draw(t, "state"),
			StateAt:        now.UnixNano() - 3600e9 + int64(order[i])*1e9,
			FinishedUnread: rapid.Bool().Draw(t, "unread"), Focused: rapid.Bool().Draw(t, "focused"),
			Subagents: rapid.IntRange(0, 2).Draw(t, "subs")}
		if rapid.Bool().Draw(t, "unknown") {
			list[i].StateAt = 0
		}
		for k := range rapid.IntRange(0, 2).Draw(t, "list") {
			list[i].SubagentList = append(list[i].SubagentList, Subagent{ID: fmt.Sprint(k), Description: "d",
				State: rapid.SampledFrom([]string{"running", "done"}).Draw(t, "sstate")})
		}
		if i > 0 && rapid.Bool().Draw(t, "child") {
			list[i].Root = &Ref{Window: fmt.Sprintf("w%d", rapid.IntRange(0, n-1).Draw(t, "root"))}
		}
	}
	return list
}

func TestBuildProp(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		list := genList(t)
		m := Build(list, now)
		perm := rapid.Permutation(list).Draw(t, "order")
		if m2 := Build(perm, now); !reflect.DeepEqual(m, m2) {
			v1, v2 := reflect.ValueOf(m), reflect.ValueOf(m2)
			for i := range v1.NumField() {
				if v1.Type().Field(i).IsExported() && !reflect.DeepEqual(v1.Field(i).Interface(), v2.Field(i).Interface()) {
					t.Fatalf("the order of the list changes %s: %+v, then %+v", v1.Type().Field(i).Name, reflect.Indirect(v1.Field(i)), reflect.Indirect(v2.Field(i)))
				}
			}
			t.Fatalf("the order of the list changes the model")
		}
		// a subagent row stands under the pane that owns it: the nearest pane row above it
		pane := ""
		for i, r := range m.Rows {
			if !r.Agent.Sub {
				pane = r.Agent.Window
			} else if r.Agent.Root == nil || r.Agent.Root.Window != pane {
				t.Fatalf("row %d (%s) stands under %q, not under its pane", i, r.Agent.Window, pane)
			}
		}
	})
}
