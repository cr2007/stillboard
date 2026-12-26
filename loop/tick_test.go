package loop

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/cr2007/stillboard/agents"
)

// display.tick_min sets the tick grid of the time updates and the wait before a new round after a spent one.
func TestTickMin(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const m = time.Minute
		r := newRig(t)
		r.writeCfg(t, `{"display":{"tick_min":15}}`)
		r.run(t)
		r.at(44 * m)
		r.wantTimes(t, 0, 15*m, 30*m)
	})
	synctest.Test(t, func(t *testing.T) {
		const s = time.Second
		r := newRig(t)
		r.writeCfg(t, `{"display":{"tick_min":15}}`)
		r.tu.list = []agents.Agent{ag("a", "idle", time.Minute)}
		r.d.err = errors.New("the link is lost")
		r.run(t)
		r.at(15*time.Minute + 25*s)
		r.wantTimes(t, 0, 10*s, 20*s, 20*s+15*time.Minute)
	})
}
