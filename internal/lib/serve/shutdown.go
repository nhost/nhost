package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// ErrShutdownTimeout reports that HTTP draining or service cleanup exceeded its budget.
var ErrShutdownTimeout = errors.New("serve: shutdown deadline exceeded")

// Each snapshot describes the runner's current phase; services publish their
// completion separately so the deadline path never acquires lifecycle locks.
type shutdownProgress struct {
	stage    string
	services []runningService
}

func (progress *shutdownProgress) logDeadline(opts Options) {
	stage := "startup"
	pending := []string{}

	if progress != nil {
		stage = progress.stage
		for i := range progress.services {
			service := &progress.services[i]
			select {
			case <-service.cleanupDone:
			default:
				pending = append(pending, service.name)
			}
		}
	}

	opts.Logger.Error("shutdown deadline exceeded",
		"timeout", opts.ShutdownTimeout, "stage", stage, "pending", pending,
		"invoking_expire", opts.Expire != nil,
	)
}

// Start the shutdown clock even if a Build has not returned. Rollback and
// HTTP shutdown use the same budget. Finishing early disarms Expire.
func shutdownBudget(
	stopping context.Context, limit time.Duration, report, expire func(),
) (func() context.Context, func()) {
	lifetime, cancelLifetime := context.WithCancel(context.WithoutCancel(stopping))
	report = sync.OnceFunc(report)

	var once sync.Once

	ctx := lifetime
	start := func() {
		budget, cancel := context.WithTimeout(lifetime, limit)
		ctx = budget //nolint:fatcontext // sync.Once publishes the shared budget to the collector and finalizer.
		context.AfterFunc(budget, func() {
			defer cancel()

			if errors.Is(budget.Err(), context.DeadlineExceeded) {
				report()

				if expire != nil {
					expire()
				}
			}
		})
	}
	budget := func() context.Context {
		once.Do(start)
		return ctx
	}
	stopStart := context.AfterFunc(stopping, func() { once.Do(start) })

	return budget, func() {
		stopStart()
		// A canceled startup can finish before the stop callback runs.
		// Disarm an unused budget without starting a new timer.
		once.Do(cancelLifetime)

		if stopping.Err() == nil {
			cancelLifetime()
			return
		}

		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) <= 0 {
			// Let the timer publish DeadlineExceeded before disarming the clock.
			<-ctx.Done()
		}

		cancelLifetime()

		// A caller can exit on Run's error before AfterFunc is scheduled.
		// Join only the report, never the caller's expiry hook.
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			report()
		}
	}
}

func shutdown(
	budget context.Context,
	server *http.Server,
	cancelRequests context.CancelFunc,
	services []runningService,
	opts Options,
) error {
	for i := range services {
		service := &services[i]
		go func() {
			service.completeCleanup(service.finish(budget, opts.ShutdownTimeout, opts.Logger))
		}()
	}

	httpErr := shutdownHTTP(budget, server, cancelRequests, opts.CleanupReserve, opts.Logger)

	return awaitServiceCleanup(budget, services, httpErr)
}

func shutdownHTTP(
	budget context.Context,
	server *http.Server,
	cancelRequests context.CancelFunc,
	reserve time.Duration,
	logger *slog.Logger,
) error {
	cutoff := budget
	if reserve > 0 {
		hardDeadline, _ := budget.Deadline()

		var cancel context.CancelFunc

		cutoff, cancel = context.WithDeadline(budget, hardDeadline.Add(-reserve))
		defer cancel()
	}

	httpErr := server.Shutdown(cutoff)

	if errors.Is(httpErr, context.DeadlineExceeded) {
		cancelRequests()

		httpErr = errors.Join(ErrShutdownTimeout, httpErr, server.Close())

		logger.Info("interrupted remaining HTTP requests")
	} else if httpErr != nil {
		httpErr = fmt.Errorf("draining HTTP: %w", httpErr)
	}

	return httpErr
}

// Both shutdown and rollback report every service result available by the deadline.
func awaitServiceCleanup(ctx context.Context, services []runningService, err error) error {
	for i := range services {
		err = errors.Join(err, services[i].awaitClose(ctx))
	}

	if budgetExpired(ctx) && !errors.Is(err, ErrShutdownTimeout) {
		return errors.Join(ErrShutdownTimeout, err)
	}

	return err
}

// Check the monotonic deadline directly: the timer delivering ctx.Done can
// lose a scheduling race to a user returning at or after that deadline.
func budgetExpired(ctx context.Context) bool {
	deadline, ok := ctx.Deadline()

	return ctx.Err() != nil || (ok && time.Until(deadline) <= 0)
}

type shutdownKey struct{}

// AfterShutdown starts protocol-specific teardown once the HTTP server starts
// draining. Non-upgraded handlers retain their regular request contexts.
func AfterShutdown(ctx context.Context, f func()) func() bool {
	if shutdown, ok := ctx.Value(shutdownKey{}).(context.Context); ok {
		//nolint:contextcheck // This callback follows server drain, which is separate from request cancellation.
		return context.AfterFunc(shutdown, f)
	}

	return func() bool { return false }
}
