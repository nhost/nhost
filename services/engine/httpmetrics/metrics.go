// Package httpmetrics records HTTP traffic for services embedded in the engine.
package httpmetrics

import (
	"net/http"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/net/http/httpguts"
)

// Metrics owns one engine listener's collectors, independent of the default registry.
type Metrics struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	inFlight *prometheus.GaugeVec
	duration *prometheus.HistogramVec
}

// New initializes zero-valued series for each embedded service.
func New(services ...string) *Metrics {
	labels := []string{"embedded_service"}
	longRequests := []float64{15, 30, 60, 120, 300}
	m := &Metrics{
		registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(
			prometheus.CounterOpts{ //nolint:exhaustruct // Use Prometheus defaults for optional settings.
				Name: "nhost_engine_http_requests_total",
				Help: "HTTP requests received by the embedded service.",
			},
			labels,
		),
		inFlight: prometheus.NewGaugeVec(
			prometheus.GaugeOpts{ //nolint:exhaustruct // Use Prometheus defaults for optional settings.
				Name: "nhost_engine_http_requests_in_flight",
				Help: "HTTP requests currently handled by the embedded service.",
			},
			labels,
		),
		duration: prometheus.NewHistogramVec(
			prometheus.HistogramOpts{ //nolint:exhaustruct // Use Prometheus defaults for optional settings.
				Name:    "nhost_engine_http_request_duration_seconds",
				Help:    "HTTP handler duration in seconds, excluding upgrade attempts.",
				Buckets: append(prometheus.DefBuckets, longRequests...),
			},
			labels,
		),
	}
	m.registry.MustRegister(m.requests, m.inFlight, m.duration)

	for _, service := range services {
		m.requests.WithLabelValues(service)
		m.inFlight.WithLabelValues(service)
		m.duration.WithLabelValues(service)
	}

	return m
}

// Handler exposes only the engine's collectors.
func (m *Metrics) Handler() http.Handler {
	var opts promhttp.HandlerOpts
	return promhttp.HandlerFor(m.registry, opts)
}

// Middleware records requests without changing the writer's streaming or hijacking capabilities.
func (m *Metrics) Middleware(service string, next http.Handler) http.Handler {
	requests := m.requests.WithLabelValues(service)
	inFlight := m.inFlight.WithLabelValues(service)
	duration := m.duration.WithLabelValues(service)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Inc()

		inFlight.Inc()
		defer inFlight.Dec()

		if !upgradeAttempt(r.Header) {
			start := time.Now()
			defer func() { duration.Observe(time.Since(start).Seconds()) }()
		}

		next.ServeHTTP(w, r)
	})
}

func upgradeAttempt(header http.Header) bool {
	return strings.TrimSpace(header.Get("Upgrade")) != "" &&
		httpguts.HeaderValuesContainsToken(header.Values("Connection"), "upgrade")
}
