package app

import (
	"sync"
	"time"
)

// lostAfter is how long the display can be not found before a desktop notification tells the person.
var lostAfter = 10 * time.Minute

// lostAlarm shows one notification when the display stays not found for [lostAfter], and closes it when the display
// is found again. The window is often closed, and the panel keeps its last frame, so nothing else shows the loss.
type lostAlarm struct {
	show  func() // shows the notification
	close func() // removes it

	mu    sync.Mutex
	timer *time.Timer // runs from the first "not_found" to the next "connected"
}

// link takes the link state of a new status. A try in between ("connecting", "failed") does not start the wait
// again, so the notification comes once for each loss.
func (a *lostAlarm) link(state string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	switch {
	case state == "not_found" && a.timer == nil:
		a.timer = time.AfterFunc(lostAfter, a.show)
	case state == "connected" && a.timer != nil:
		a.timer.Stop()
		a.timer = nil
		a.close()
	}
}
