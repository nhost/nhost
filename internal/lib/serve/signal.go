package serve

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// SignalContext cancels a command on SIGINT or SIGTERM. It restores default
// signal handling on cancellation so a second signal can terminate the process.
func SignalContext(parent context.Context) (context.Context, context.CancelFunc) {
	ctx, stop := signal.NotifyContext(parent, os.Interrupt, syscall.SIGTERM)
	restore := context.AfterFunc(ctx, stop)

	return ctx, func() {
		restore()
		stop()
	}
}
