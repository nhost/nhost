// Package serve runs HTTP handlers on a shared listener alongside services
// that own their resources and background work. It does not manage process signals.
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
	IdleTimeout       time.Duration
	ReadHeaderTimeout time.Duration
	ShutdownTimeout   time.Duration // required and positive; shared across shutdown steps
}

// Service holds the resources and hooks returned by a successful Build.
type Service struct {
	// Handler serves HTTP requests. At least one built service must set it.
	// With multiple handlers, each needs a distinct, non-overlapping mount path.
	Handler http.Handler

	// Background is optional. Run starts it after binding and cancels it after HTTP drain.
	Background func(context.Context) error

	// Close optionally releases resources. Run calls it once, only after Background
	// returns or if it never started. Close must begin cleanup even with an expired
	// context; the deadline bounds the caller's wait. If Background misses the
	// deadline, Close runs after it returns, on a fresh bounded context.
	// If HTTP draining uses up the deadline, an active request can still be
	// running when service cleanup begins.
	Close func(context.Context) error
}

// RequestTimeouts limits request reads and response writes. A zero value for
// either limit means unlimited. Negative limits are invalid.
//
// A lone unmounted handler uses them as the native net/http ReadTimeout and
// WriteTimeout, so its read clock starts when the server begins reading the
// request, headers included, and zero header and idle options inherit
// ReadTimeout as net/http defines.
//
// With mounted handlers the server runs with an internal native read and
// write fallback. It bounds requests net/http answers before routing, such as
// OPTIONS *, and the mux's own 404s and redirects. Reading the headers is
// bounded only by Options.ReadHeaderTimeout: net/http enforces the read
// fallback once the headers have arrived, so a caller that mounts services
// should set a header timeout. A matched service replaces that fallback at
// dispatch with its own limits, measured from dispatch: Write always, Read
// only for requests with a body; a zero limit clears the deadline, so the
// service can take as long as it needs. Options.ReadHeaderTimeout and
// IdleTimeout keep their own meaning in mounted mode, with zero meaning no
// timeout rather than inheriting the fallback. If setting a mounted deadline
// fails, the runner logs the error and returns 500 without calling the handler.
type RequestTimeouts struct {
	Read  time.Duration
	Write time.Duration
}

// Definition names a service and provides its startup function. Build must
// return or panic; runtime.Goexit (for example, through t.FailNow) is not
// supported and skips the runner's rollback. Build releases its own partial
// resources if it returns an error or panics. Run rolls back earlier successful
// builds before propagating a Build panic. A successful Build returns a non-nil
// Service.
type Definition struct {
	Name      string // used in logs and errors, independent of routing
	MountPath string // a clean absolute path, or empty for a lone handler at the root
	Timeouts  RequestTimeouts
	Build     func(context.Context, *slog.Logger) (*Service, error)
}

// Mount returns a copy of def configured to serve under path on the shared listener.
// Run rejects an invalid, duplicate or overlapping path before building any
// service. The handler sees requests with the path removed: from URL.Path, and
// from URL.RawPath when that starts with the path's canonical escaped form;
// other spellings of the path get a 404. A 301 or 307 that only adds or removes
// one trailing slash on the handler's own request path, with the same query,
// keeps the mount in its Location, however the router escapes the path; other
// redirects, including case-only corrections, pass through unchanged. Trusted ingress prefixes, such as
// X-Forwarded-Prefix, are not handled here.
func Mount(path string, def Definition) Definition {
	def.MountPath = path

	return def
}
