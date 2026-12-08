package loop

import (
	"context"
	"log"
	"time"

	"github.com/cr2007/stillboard/config"
)

// SendStop sends the stop frame with the time at to d, logs the result and gives the error. The crash watchdog uses
// it. It does not close d.
func SendStop(ctx context.Context, d Display, c config.Config, at time.Time, log *log.Logger) error {
	return (&loop{d: d, c: c, log: log}).stopAt(ctx, at)
}
