package httpmetrics_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/nhost/nhost/services/engine/httpmetrics"
	"github.com/stretchr/testify/assert"
)

func TestMiddleware(t *testing.T) {
	t.Parallel()

	for _, tt := range []struct {
		name       string
		connection []string
		upgrade    string
		samples    string
	}{
		{"ordinary", nil, "", "1"},
		{"mixed case", []string{"UpGrAdE"}, "websocket", "0"},
		{"second line", []string{"close", "upgrade"}, "h2c", "0"},
		{"comma separated", []string{"keep-alive,\tUpgrade , foo"}, "websocket", "0"},
		{"substring", []string{"not-upgrade"}, "websocket", "1"},
		{"missing connection", nil, "websocket", "1"},
		{"empty protocol", []string{"upgrade"}, "", "1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			m := httpmetrics.New("auth")
			w := httptest.NewRecorder()
			r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
			r.Header["Connection"] = tt.connection
			r.Header.Set("Upgrade", tt.upgrade)

			handler := m.Middleware(
				"auth",
				http.HandlerFunc(func(gotW http.ResponseWriter, gotR *http.Request) {
					assert.Same(t, w, gotW)
					assert.Same(t, r, gotR)
					gotW.WriteHeader(http.StatusNoContent)
				}),
			)
			handler.ServeHTTP(w, r)
			assert.Equal(t, http.StatusNoContent, w.Code)
			body := scrape(t, m)
			assert.Contains(t, body, `nhost_engine_http_requests_total{embedded_service="auth"} 1`)
			assert.Contains(
				t,
				body,
				`nhost_engine_http_request_duration_seconds_count{embedded_service="auth"} `+tt.samples,
			)
		})
	}
}

func TestPanicPropagates(t *testing.T) {
	t.Parallel()

	m := httpmetrics.New("auth")
	handler := m.Middleware(
		"auth",
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }),
	)
	assert.PanicsWithValue(t, http.ErrAbortHandler, func() {
		handler.ServeHTTP(
			httptest.NewRecorder(),
			httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil),
		)
	})
	body := scrape(t, m)
	assert.Contains(t, body, `nhost_engine_http_requests_total{embedded_service="auth"} 1`)
	assert.Contains(t, body, `nhost_engine_http_requests_in_flight{embedded_service="auth"} 0`)
}

func scrape(t *testing.T, m *httpmetrics.Metrics) string {
	t.Helper()

	w := httptest.NewRecorder()
	m.Handler().
		ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/metrics", nil))
	assert.Equal(t, http.StatusOK, w.Code)

	return w.Body.String()
}
