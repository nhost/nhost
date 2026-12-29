package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	oapimw "github.com/nhost/nhost/internal/lib/oapi/middleware"
	"github.com/nhost/nhost/internal/lib/serve"
)

func serveHasuraProxy(
	proxy http.Handler,
	w http.ResponseWriter,
	r *http.Request,
) {
	if r.Header.Get("Upgrade") == "" {
		proxy.ServeHTTP(w, r)

		return
	}

	// ReverseProxy closes its upstream on request cancellation. Wake both
	// downstream directions too, since a half-closed peer can leave the proxy
	// waiting on a blocked write. Keep the native socket and its CloseWrite.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var stop, unlink func() bool

	defer func() {
		if stop != nil {
			stop()
			unlink()
		}
	}()

	proxy.ServeHTTP(proxyUpgradeWriter{
		ResponseWriter: w,
		onHijack: func(conn net.Conn) {
			unlink = serve.AfterShutdown(ctx, cancel)
			stop = context.AfterFunc(
				ctx,
				func() {
					if err := conn.SetDeadline(
						time.Now(),
					); err != nil &&
						!errors.Is(err, net.ErrClosed) {
						oapimw.LoggerFromContext(ctx).WarnContext(
							ctx,
							"interrupting cancelled Hasura upgrade",
							"error",
							err,
						)
					}
				},
			)
		},
	}, r.WithContext(ctx))
}

type proxyUpgradeWriter struct {
	http.ResponseWriter

	onHijack func(net.Conn)
}

func (w proxyUpgradeWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w proxyUpgradeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	conn, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, fmt.Errorf("hijacking Hasura upgrade: %w", err)
	}

	w.onHijack(conn)

	return conn, rw, nil
}
