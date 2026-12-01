// Package serve runs a single HTTP handler alongside services that own their
// own resources and background work. It does not manage process signals.
package serve

import (
	"context"
	"log/slog"
	"net/http"
	"time"
)

// Options configures the public listener and its lifecycle.
type Options struct {
	Logger            *slog.Logger // required; passed unchanged to Build
	Addr              string       // empty means ":http"
	ReadTimeout       time.Duration
	WriteTimeout      time.Duration
	IdleTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	ShutdownTimeout   time.Duration // required and positive; shared across shutdown steps
}

// Service holds the resources and hooks returned by a successful Build.
type Service struct {
	// Handler serves HTTP requests. Exactly one built service must set it.
	Handler http.Handler

	// Background is optional. Run starts it after binding and cancels it after HTTP drain.
	Background func(context.Context) error

	// Close optionally releases resources. Run calls it once, only after Background
	// returns or if it never started. Close must begin cleanup even with an expired
	// context; the deadline bounds the caller's wait. If Background misses the
	// deadline, Close runs after it returns, on a fresh bounded context.
	Close func(context.Context) error
}

// Definition names a service and provides its startup function. A failing Build
// releases its own partial resources; a successful Build returns a non-nil Service.
type Definition struct {
	Name  string
	Build func(context.Context, *slog.Logger) (*Service, error)
}
