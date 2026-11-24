// Package telemetry holds logs, metrics and alert transitions. Nothing here may
// block or fail a business transaction (NFR: telemetry is best effort).
package telemetry

import (
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

type Telemetry struct {
	Registry *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

func New() *Telemetry {
	t := &Telemetry{
		Registry: prometheus.NewRegistry(),
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "thekujie_http_requests_total", Help: "HTTP requests by route and status class."}, []string{"method", "route", "status"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "thekujie_http_request_seconds", Help: "HTTP request duration.", Buckets: []float64{.01, .025, .05, .1, .25, .5, 1, 2.5, 5}}, []string{"method", "route"}),
	}
	t.Registry.MustRegister(t.requests, t.duration)
	return t
}

// Stats is one cheap snapshot of queue and feed state.
type Stats struct {
	OutboxPending int
	OutboxOldest  float64 // seconds
	SyncPosition  int64
}

// WatchStats exposes business, job and sync gauges, read at scrape time so no
// background loop and no stale value. A failed read reports 0 rather than an error.
func (t *Telemetry) WatchStats(read func() (Stats, error)) {
	gauge := func(name, help string, pick func(Stats) float64) {
		t.Registry.MustRegister(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: name, Help: help}, func() float64 {
			st, err := read()
			if err != nil {
				return 0
			}
			return pick(st)
		}))
	}
	gauge("thekujie_outbox_pending", "Outbox jobs waiting or retrying.", func(s Stats) float64 { return float64(s.OutboxPending) })
	gauge("thekujie_outbox_oldest_pending_seconds", "Age of the oldest waiting outbox job.", func(s Stats) float64 { return s.OutboxOldest })
	gauge("thekujie_sync_position", "Latest published change feed position.", func(s Stats) float64 { return float64(s.SyncPosition) })
}

// Handler serves the Prometheus text format.
func (t *Telemetry) Handler() http.Handler {
	return promhttp.HandlerFor(t.Registry, promhttp.HandlerOpts{})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) { w.status = code; w.ResponseWriter.WriteHeader(code) }

// Flush keeps SSE working through the wrapper.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Observe records one finished request; route must be a pattern, never a raw path.
func (t *Telemetry) Observe(method, route string, status int, d time.Duration) {
	t.requests.WithLabelValues(method, route, strconv.Itoa(status/100)+"xx").Inc()
	t.duration.WithLabelValues(method, route).Observe(d.Seconds())
}

// Middleware records RED metrics. The label is the mux pattern, never the raw
// path, so ids and tokens cannot explode cardinality or leak into metrics.
func (t *Telemetry) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)
		route := r.Pattern
		if route == "" {
			route = "unmatched"
		} else if i := strings.IndexByte(route, ' '); i >= 0 {
			route = route[i+1:]
		}
		t.requests.WithLabelValues(r.Method, route, strconv.Itoa(sw.status/100)+"xx").Inc()
		t.duration.WithLabelValues(r.Method, route).Observe(time.Since(start).Seconds())
	})
}

var secretKeys = map[string]bool{"password": true, "token": true, "authorization": true, "cookie": true, "secret": true, "csrf": true, "pin": true}

// NewLogger writes JSON and masks secret-looking attribute keys.
func NewLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{ReplaceAttr: Redact}))
}

func Redact(_ []string, a slog.Attr) slog.Attr {
	if secretKeys[strings.ToLower(a.Key)] {
		a.Value = slog.StringValue("[redacted]")
	}
	return a
}
