package loop

import (
	"context"
	"log"
	"time"

	"github.com/cr2007/stillboard/config"
)

// SendStop tries the stop frame with the time at once on d, logs the result and gives the error. The crash watchdog
// uses it. It does not close d.
func SendStop(ctx context.Context, d Display, c config.Config, at time.Time, log *log.Logger) error {
	ctx, cancel := context.WithTimeout(ctx, StopWait)
	defer cancel()
	return (&loop{d: d, c: c, log: log}).stopTry(ctx, at)
}
