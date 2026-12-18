package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"
	"testing/synctest"
	"time"
)

type entraRequestKey struct{}

type entraRoundTrip func(*http.Request) (*http.Response, error)

func (fn entraRoundTrip) RoundTrip(req *http.Request) (*http.Response, error) {
	return fn(req)
}

func entraTestResponse(kid string) *http.Response {
	modulus := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xff}, 256))
	body := fmt.Sprintf(
		`{"keys":[{"kty":"RSA","kid":%q,"use":"sig","issuer":%q,"n":%q,"e":"AQAB"}]}`,
		kid,
		entraIssuerTemplate,
		modulus,
	)

	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}
}

func TestEntraKeyRefresh(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32

		cache := newEntraKeyCache(entraRoundTrip(func(*http.Request) (*http.Response, error) {
			switch calls.Add(1) {
			case 1:
				return entraTestResponse("first"), nil
			case 2, 4:
				return nil, io.ErrUnexpectedEOF
			default:
				return entraTestResponse("second"), nil
			}
		}))
		cache.logger = slog.New(slog.DiscardHandler)

		steps := []struct {
			advance time.Duration
			kid     string
			wantErr error
			calls   int32
		}{
			{0, "first", nil, 1},
			{4 * time.Minute, "missing", ErrEntraSigningKeyMismatch, 1},
			{time.Minute, "second", errEntraKeysUnavailable, 2},
			{0, "first", nil, 2},
			{4 * time.Minute, "another", errEntraKeysUnavailable, 2},
			{time.Minute, "second", nil, 3},
			{0, "first", ErrEntraSigningKeyMismatch, 3},
			{time.Hour - time.Second, "second", nil, 3},
			{time.Second, "second", errEntraKeysUnavailable, 4},
			{time.Minute, "second", errEntraKeysUnavailable, 4},
			{4 * time.Minute, "second", nil, 5},
		}
		for i, step := range steps {
			time.Sleep(step.advance)

			got, err := cache.lookup(t.Context(), step.kid, "issuer")
			if !errors.Is(err, step.wantErr) || (got == nil) != (step.wantErr != nil) ||
				calls.Load() != step.calls {
				t.Fatalf(
					"step %d: error=%v calls=%d, want error=%v calls=%d",
					i,
					err,
					calls.Load(),
					step.wantErr,
					step.calls,
				)
			}
		}
	})
}

func TestEntraConcurrentRefresh(t *testing.T) {
	t.Parallel()

	synctest.Test(t, func(t *testing.T) {
		var calls atomic.Int32

		release := make(chan struct{})
		cache := newEntraKeyCache(entraRoundTrip(func(req *http.Request) (*http.Response, error) {
			calls.Add(1)
			<-release

			if req.Context().Value(entraRequestKey{}) != nil {
				t.Error("refresh reads the context of a request that has ended")
			}

			return entraTestResponse("shared"), nil
		}))

		ctx, cancel := context.WithCancel(
			context.WithValue(t.Context(), entraRequestKey{}, "first request"),
		)

		canceled := make(chan error, 1)
		go func() {
			_, err := cache.lookup(ctx, "shared", "issuer")
			canceled <- err
		}()

		synctest.Wait()

		const count = 20

		results := make(chan error, count)
		for range count {
			go func() {
				_, err := cache.lookup(t.Context(), "shared", "issuer")
				results <- err
			}()
		}

		synctest.Wait()

		if calls.Load() != 1 || len(results) != 0 {
			t.Fatal("expected all waiters to share a pending refresh")
		}

		cancel()

		if err := <-canceled; !errors.Is(err, context.Canceled) {
			t.Fatalf("expected canceled waiter, got %v", err)
		}

		close(release)

		for range count {
			if err := <-results; err != nil {
				t.Fatalf("waiting for shared key: %v", err)
			}
		}

		if calls.Load() != 1 {
			t.Fatalf("got %d refreshes; want 1", calls.Load())
		}
	})
}

// entraKeyLogLine is the only record a failed refresh may write. It carries a
// fixed reason and, for HTTP failures, the status code: never the error text.
func entraKeyLogLine(reason, status string) string {
	return `{"level":"WARN","msg":"Entra signing keys unavailable, treating email domains as unverified",` +
		`"reason":"` + reason + `"` + status + "}\n"
}

func entraTestLogger(out io.Writer) *slog.Logger {
	return slog.New(slog.NewJSONHandler(out, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, attr slog.Attr) slog.Attr {
			if attr.Key == slog.TimeKey {
				return slog.Attr{}
			}

			return attr
		},
	}))
}

type entraKeyResponse struct {
	status                     int
	body                       string
	readErr, sendErr, timedOut bool
}

func (r entraKeyResponse) roundTrip(req *http.Request) (*http.Response, error) {
	switch {
	case r.timedOut:
		<-req.Context().Done()
		return nil, fmt.Errorf("request timed out: %w", req.Context().Err())
	case r.sendErr:
		return nil, io.ErrUnexpectedEOF
	}

	var body io.Reader = strings.NewReader(r.body)
	if r.readErr {
		body = iotest.ErrReader(io.ErrUnexpectedEOF)
	}

	return &http.Response{
		StatusCode: r.status,
		Header:     http.Header{"Location": {"https://unexpected.invalid"}},
		Body:       io.NopCloser(body),
	}, nil
}

func TestEntraUnavailableKeys(t *testing.T) {
	t.Parallel()

	invalid := entraKeyLogLine("invalid_response", "")
	network := entraKeyLogLine("network", "")

	tests := []struct {
		name       string
		response   entraKeyResponse
		wantLogged string
	}{
		{
			name:       "redirect",
			response:   entraKeyResponse{status: http.StatusFound},
			wantLogged: entraKeyLogLine("http_status", `,"status":302`),
		},
		{
			name:       "error status",
			response:   entraKeyResponse{status: http.StatusServiceUnavailable},
			wantLogged: entraKeyLogLine("http_status", `,"status":503`),
		},
		{name: "transport failure", response: entraKeyResponse{sendErr: true}, wantLogged: network},
		{
			name:       "read failure",
			response:   entraKeyResponse{status: http.StatusOK, readErr: true},
			wantLogged: network,
		},
		{
			name:       "malformed",
			response:   entraKeyResponse{status: http.StatusOK, body: "{"},
			wantLogged: invalid,
		},
		{
			name:       "empty set",
			response:   entraKeyResponse{status: http.StatusOK, body: `{"keys":[]}`},
			wantLogged: invalid,
		},
		{
			name:       "unusable set",
			response:   entraKeyResponse{status: http.StatusOK, body: `{"keys":[{}]}`},
			wantLogged: invalid,
		},
		{
			name: "missing material",
			response: entraKeyResponse{
				status: http.StatusOK,
				body:   `{"keys":[{"kid":"id","kty":"RSA"}]}`,
			},
			wantLogged: invalid,
		},
		{
			name: "invalid base64",
			response: entraKeyResponse{
				status: http.StatusOK,
				body:   `{"keys":[{"kid":"id","kty":"RSA","n":"!","e":"AQAB"}]}`,
			},
			wantLogged: invalid,
		},
		{
			name: "oversize",
			response: entraKeyResponse{
				status: http.StatusOK,
				body: `{"keys":[{"kid":"id","kty":"RSA","n":"AQAB","e":"AQAB"}]}` +
					strings.Repeat(" ", 1<<20),
			},
			wantLogged: invalid,
		},
		{
			name:       "timeout",
			response:   entraKeyResponse{timedOut: true},
			wantLogged: entraKeyLogLine("timeout", ""),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			synctest.Test(t, func(t *testing.T) {
				var (
					calls  atomic.Int32
					logged bytes.Buffer
				)

				cache := newEntraKeyCache(
					entraRoundTrip(func(req *http.Request) (*http.Response, error) {
						calls.Add(1)
						return tt.response.roundTrip(req)
					}),
				)
				cache.logger = entraTestLogger(&logged)

				start := time.Now()

				for range 2 {
					key, err := cache.lookup(t.Context(), "id", "issuer")
					if key != nil || !errors.Is(err, errEntraKeysUnavailable) {
						t.Fatalf("expected unavailable keys, got error %v", err)
					}
				}

				if calls.Load() != 1 || time.Since(start) > 10*time.Second {
					t.Fatal("key fetch exceeded the request or time bound")
				}

				if logged.String() != tt.wantLogged {
					t.Errorf("logged %q, want %q", logged.String(), tt.wantLogged)
				}
			})
		})
	}
}
