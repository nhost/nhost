package serve

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/felixge/httpsnoop"
)

const (
	controlBodyWindow   = time.Second
	abandonedBodyWindow = 10 * time.Second
)

// RequestTimeouts overrides a route's read and write deadlines after the
// headers have arrived. Zero removes the corresponding absolute deadline.
type RequestTimeouts struct {
	Read, Write time.Duration
}

func installHTTP(
	server *http.Server,
	mux *http.ServeMux,
	native RequestTimeouts,
	opts Options,
) {
	optionsPolicy := native
	optionsPolicy.Read = 0
	options := requestHandler(
		http.HandlerFunc(writeGeneralOptions),
		native,
		optionsPolicy,
		opts.Logger,
		controlBodyWindow,
	)

	// Handle OPTIONS * here so the server's automatic response cannot bypass body deadlines.
	server.DisableGeneralOptionsHandler = true
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodOptions && r.RequestURI == "*" {
			options.ServeHTTP(w, r)

			return
		}

		if opts.BeforeRouting != nil {
			opts.BeforeRouting(r)
		}

		// Mux-generated responses bypass the service's unread-body protection.
		if r.ProtoMajor == 1 && requestHasBody(r) {
			next, _ := mux.Handler(r)
			if _, matched := next.(*runningService); !matched {
				closeAfterResponse(w, r, opts.Logger)
			}
		}

		mux.ServeHTTP(w, r)
	})
}

func rejectRequest(w http.ResponseWriter, r *http.Request, logger *slog.Logger) {
	if r.ProtoMajor == 1 {
		closeAfterResponse(w, r, logger)
	}

	http.Error(w, "server is draining", http.StatusServiceUnavailable)
}

func closeAfterResponse(w http.ResponseWriter, req *http.Request, logger *slog.Logger) {
	w.Header().Set("Connection", "close")

	if requestHasBody(req) {
		setReadDeadline(req.Context(), http.NewResponseController(w), logger, controlBodyWindow)
	}
}

func writeGeneralOptions(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Length", "0")
	w.WriteHeader(http.StatusOK)
}

func prepareServerTimeouts(server *http.Server) (RequestTimeouts, RequestTimeouts) {
	defaults := RequestTimeouts{Read: server.ReadTimeout, Write: server.WriteTimeout}
	if defaults.Read > 0 {
		return defaults, defaults
	}

	// net/http can reject an unsupported Expect before any handler runs.
	// Give its body drain a deadline; matched services keep their own policy.
	server.ReadTimeout = abandonedBodyWindow

	// Preserve the previous no-timeout behavior of the inherited settings.
	if server.ReadHeaderTimeout == 0 {
		server.ReadHeaderTimeout = -1
	}

	if server.IdleTimeout == 0 {
		server.IdleTimeout = -1
	}

	return RequestTimeouts{Read: server.ReadTimeout, Write: defaults.Write}, defaults
}

func requestHandler(
	next http.Handler,
	native, policy RequestTimeouts,
	logger *slog.Logger,
	bodyWindow time.Duration,
) http.Handler {
	if policy == native && policy.Read > 0 {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		controller := http.NewResponseController(w)

		boundBodyDrain, err := applyRequestDeadlines(controller, req, native, policy)
		if err != nil {
			logger.ErrorContext(req.Context(), "applying request deadlines", "error", err)
			http.Error(w, "setting request deadlines", http.StatusInternalServerError)

			return
		}

		if boundBodyDrain {
			ctx := req.Context()
			body := &trackedBody{ReadCloser: req.Body, ended: atomic.Bool{}}
			req.Body = body
			w = announceClose(ctx, w, body)

			// Go drains an unread body after the response. After a full read, this
			// deadline would instead cancel the connection's context.
			defer func() {
				if !body.ended.Load() {
					setReadDeadline(ctx, controller, logger, bodyWindow)
				}
			}()
		}

		next.ServeHTTP(w, req)
	})
}

// One goroutine may read the body while another writes the response.
type trackedBody struct {
	io.ReadCloser

	ended atomic.Bool
}

func (b *trackedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.ended.Store(true)
	}

	return n, err //nolint:wrapcheck // Readers compare io.EOF.
}

// In full duplex, net/http sends the headers before it drains the body.
// Announce the close up front, even if the handler never calls WriteHeader.
func announceClose(
	ctx context.Context, w http.ResponseWriter, body *trackedBody,
) http.ResponseWriter {
	header := w.Header()
	announced := []string{"close"}
	header["Connection"] = announced

	return httpsnoop.Wrap(w, httpsnoop.Hooks{ //nolint:exhaustruct // Other methods pass through.
		WriteHeader: func(next httpsnoop.WriteHeaderFunc) httpsnoop.WriteHeaderFunc {
			return func(status int) {
				// A read error cancels ctx. Header.Set gives the handler's own close a new slice.
				current := header["Connection"]
				if body.ended.Load() && ctx.Err() == nil && len(current) > 0 &&
					&current[0] == &announced[0] {
					header.Del("Connection")
				}

				next(status)
			}
		},
	})
}

// The result reports whether an HTTP/1 request needs a deadline for body drain.
func applyRequestDeadlines(
	controller *http.ResponseController, req *http.Request, native, policy RequestTimeouts,
) (bool, error) {
	if policy.Write != native.Write {
		if err := controller.SetWriteDeadline(deadlineAfter(policy.Write)); err != nil {
			return false, fmt.Errorf("setting write deadline: %w", err)
		}
	}

	// On bodyless requests net/http uses reads to detect disconnects.
	// A read deadline there can cancel the handler's context.
	hasBody := requestHasBody(req)
	if hasBody && policy.Read != native.Read {
		if err := controller.SetReadDeadline(deadlineAfter(policy.Read)); err != nil {
			return false, fmt.Errorf("setting read deadline: %w", err)
		}
	}

	fullDuplex := hasBody && req.ProtoMajor == 1 && policy.Read <= 0
	if fullDuplex {
		if err := controller.EnableFullDuplex(); err != nil {
			return false, fmt.Errorf("enabling full duplex: %w", err)
		}
	}

	return fullDuplex, nil
}

func requestHasBody(r *http.Request) bool {
	return r.Body != nil && r.Body != http.NoBody && r.ContentLength != 0
}

func setReadDeadline(
	ctx context.Context,
	controller *http.ResponseController,
	logger *slog.Logger,
	window time.Duration,
) {
	// HTTP/1 sets the deadline on the raw socket. A hijacker must have
	// closed it before returning, so setting a deadline on it is harmless.
	if err := controller.SetReadDeadline(deadlineAfter(window)); err != nil &&
		!errors.Is(err, net.ErrClosed) {
		logger.ErrorContext(ctx, "setting read deadline", "error", err)
	}
}

func deadlineAfter(window time.Duration) time.Time {
	if window <= 0 {
		return time.Time{}
	}

	return time.Now().Add(window)
}
