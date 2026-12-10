package loop

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/agents"
)

// The TLC counterexample of the Converge property in spec/tla/Loop.tla: a change on a quiet board (no agent
// works or waits, so no tick), three failed tries while the display is out of reach, then the display is back. No
// trigger comes, so the frame must not wait for one forever: a new round starts one tick time after the last try.
func TestSpecQuietBoardRetriesAfterRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const s = time.Second
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		r.run(t)
		r.d.mu.Lock()
		r.d.err = errors.New("the link is lost")
		r.d.mu.Unlock()
		r.at(time.Minute) // the agent is done: a new frame, and still no tick
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{ag("a", "done", 0)} })
		r.fire()
		r.at(2 * time.Minute)
		r.d.mu.Lock()
		r.d.err = nil // the display is back
		r.d.mu.Unlock()
		r.at(time.Hour)
		r.wantTimes(t, 0, 60*s, 70*s, 80*s, 80*s+tickEvery)
	})
}

// The TLC counterexample of Converge in spec/tla/Loop_lostack.cfg: a try fails after the panel showed its frame
// (the link drops during the refresh), then the board goes back to the frame that l.st.Frame holds. The pass finds
// the same frame and sends nothing, so the panel keeps the frame of the failed try.
func TestSpecFailedTryThenRevert(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		t.Skip("needs go-opendisplay: can Device.Update return an error after the panel shows the frame? " +
			"If yes, a failed try must not leave l.st.Frame as the panel state")
		const s = time.Second
		r := newRig(t)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		before := r.tu.list[0]
		r.run(t)
		r.d.mu.Lock()
		r.d.err = errors.New("the link is lost") // here: after the refresh started
		r.d.mu.Unlock()
		r.at(time.Minute)
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{ag("a", "done", 0)} })
		r.fire()
		r.at(2 * time.Minute)
		r.d.mu.Lock()
		r.d.err = nil
		r.d.mu.Unlock()
		r.tu.edit(func([]agents.Agent) []agents.Agent { return []agents.Agent{before} })
		r.fire()
		r.at(time.Hour)
		r.wantTimes(t, 0, 60*s, 70*s, 80*s, 120*s)
	})
}
