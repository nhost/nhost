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

// Definition describes a service and the patterns that select its handler.
// Run requires at least one ServeMux pattern across the definitions. A service
// with no HTTP handler leaves Patterns empty. Request deadlines default to the
// server's read and write timeouts.
type Definition struct {
	Name     string
	Patterns []string
	Timeouts *RequestTimeouts

	// Build runs before the listener binds and owns partial cleanup on failure.
	Build func(context.Context, *slog.Logger) (*Service, error)
}

// Service holds the HTTP handler and lifecycle hooks returned by a successful Build.
type Service struct {
	// Handler is required for a definition with patterns. Upgraded protocols use AfterShutdown to start
	// closing their connections and own them until the handler returns.
	Handler http.Handler

	// Background is optional. Run starts it after binding the listener.
	// A worker returning initiates shutdown.
	// It cancels it after this service's handlers return (including
	// hijacking handlers) or at the shutdown deadline.
	Background func(context.Context) error

	// Close releases resources after this service's handlers and Background return.
	// Run waits up to its shutdown deadline. If the service becomes idle later
	// and the process is still alive, Close runs once with a fresh timeout.
	// Startup rollback also calls Close on services that built successfully.
	Close func(context.Context) error
}

// One runtime entry owns the handler, worker, and cleanup for a service.
type runningService struct {
	Service

	stopping     <-chan struct{}
	logger       *slog.Logger
	name         string
	requests     sync.RWMutex // Requests hold a read lock. Shutdown takes the write lock.
	cancelWorker context.CancelFunc
	workerDone   chan struct{}
	workerErr    error // Read after workerDone is closed.
	cleanupDone  chan struct{}
	cleanupErr   error // Read after cleanupDone is closed.
}

func (service *runningService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if service.requests.TryRLock() {
		select {
		case <-service.stopping:
			service.requests.RUnlock()
		default:
			defer service.requests.RUnlock()

			service.Handler.ServeHTTP(w, r)

			return
		}
	}

	rejectRequest(w, r, service.logger)
}

func (service *runningService) startBackground(ctx context.Context, stop context.CancelCauseFunc) {
	if service.Background == nil {
		return
	}

	ctx, service.cancelWorker = context.WithCancel(ctx)
	service.workerDone = make(chan struct{})

	go func() {
		err := service.Background(ctx)
		if err != nil && !isOnlyCancellation(err, ctx.Err()) {
			service.workerErr = fmt.Errorf("running background for %s: %w", service.name, err)
		}

		close(service.workerDone)
		stop(service.workerErr)
	}()
}

// Wait for users of this service before releasing it, even if Run has
// already returned.
func (service *runningService) finish(
	budget context.Context,
	lateTimeout time.Duration,
	logger *slog.Logger,
) error {
	service.requests.Lock()
	defer service.requests.Unlock()

	if service.cancelWorker != nil {
		service.cancelWorker()
		<-service.workerDone
	}

	ctx := budget
	if service.Close != nil && budgetExpired(budget) {
		var cancel context.CancelFunc

		ctx, cancel = context.WithTimeout(context.WithoutCancel(budget), lateTimeout)
		defer cancel()
	}

	err := errors.Join(service.close(ctx), service.workerErr)
	if err != nil && budgetExpired(budget) {
		logger.Error("late service cleanup failed", "service", service.name, "error", err)
	}

	return err
}

func (service *runningService) close(ctx context.Context) error {
	if service.Close == nil {
		return nil
	}

	if err := service.Close(ctx); err != nil {
		return fmt.Errorf("closing %s: %w", service.name, err)
	}

	return nil
}

func (service *runningService) completeCleanup(err error) {
	service.cleanupErr = err
	close(service.cleanupDone)
}

func (service *runningService) awaitClose(ctx context.Context) error {
	select {
	case <-service.cleanupDone:
		return service.cleanupErr
	case <-ctx.Done():
	}

	// If both were ready, prefer the published result.
	select {
	case <-service.cleanupDone:
		return service.cleanupErr
	default:
	}

	err := fmt.Errorf("waiting for %s: %w", service.name, ctx.Err())
	// A worker can finish while its handler or Close still holds the service.
	select {
	case <-service.workerDone:
		return errors.Join(err, service.workerErr)
	default:
		return err
	}
}

// Inspect every leaf so a joined error is not suppressed just because one
// branch reports cancellation.
func isOnlyCancellation(err, canceled error) bool {
	if canceled == nil {
		return false
	}

	if joined, ok := err.(interface{ Unwrap() []error }); ok {
		for _, child := range joined.Unwrap() {
			if !isOnlyCancellation(child, canceled) {
				return false
			}
		}

		return true
	}

	if child := errors.Unwrap(err); child != nil {
		return isOnlyCancellation(child, canceled)
	}

	return errors.Is(err, canceled)
}
