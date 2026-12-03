package booking

import (
	"context"
	"log/slog"
	"time"
)

// RunExpiryWorker releases abandoned reservations until ctx is cancelled.
// It is safe to run on several instances at once: every release is guarded
// by a conditional UPDATE, so stock is released exactly once.
func RunExpiryWorker(ctx context.Context, svc *Service, interval time.Duration, log *slog.Logger) {
	const batch = 100
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for {
				n, err := svc.ExpireDue(ctx, batch)
				if err != nil {
					log.Error("expire pending bookings", "error", err)
				}
				if n > 0 {
					log.Info("expired pending bookings", "count", n)
				}
				if err != nil || n < batch {
					break
				}
			}
		}
	}
}
