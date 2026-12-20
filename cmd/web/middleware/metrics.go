package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

type HTTPMetrics struct {
	requestsTotal   *prometheus.CounterVec
	requestDuration *prometheus.HistogramVec
	responseSize    *prometheus.HistogramVec
	requestsActive  prometheus.Gauge
	panicsTotal     *prometheus.CounterVec
}

var DefaultHTTPMetrics = NewHTTPMetrics(prometheus.DefaultRegisterer)

func NewHTTPMetrics(reg prometheus.Registerer) *HTTPMetrics {
	metrics := &HTTPMetrics{
		requestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_requests_total",
			Help: "Total HTTP requests handled by the service.",
		}, []string{"method", "route", "status"}),
		requestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_request_duration_seconds",
			Help:    "HTTP request latency by route and response status.",
			Buckets: prometheus.DefBuckets,
		}, []string{"method", "route", "status"}),
		responseSize: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "http_response_size_bytes",
			Help:    "HTTP response body size by route.",
			Buckets: prometheus.ExponentialBuckets(100, 10, 6), // 100 B .. 10 MB
		}, []string{"method", "route"}),
		requestsActive: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "http_requests_in_flight",
			Help: "Current number of in-flight HTTP requests.",
		}),
		panicsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "http_panics_total",
			Help: "Total recovered HTTP handler panics.",
		}, []string{"method", "route"}),
	}

	if reg != nil {
		reg.MustRegister(
			metrics.requestsTotal,
			metrics.requestDuration,
			metrics.responseSize,
			metrics.requestsActive,
			metrics.panicsTotal,
		)
	}

	return metrics
}

func ObserveHTTP(metrics *HTTPMetrics) func(http.Handler) http.Handler {
	if metrics == nil {
		metrics = DefaultHTTPMetrics
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			tracker := newResponseTracker(w)
			startedAt := time.Now()

			metrics.requestsActive.Inc()
			defer metrics.requestsActive.Dec()

			next.ServeHTTP(tracker, r)

			status := strconv.Itoa(tracker.status)
			route := routeLabel(r)
			metrics.requestsTotal.WithLabelValues(r.Method, route, status).Inc()
			metrics.requestDuration.WithLabelValues(r.Method, route, status).Observe(time.Since(startedAt).Seconds())
			metrics.responseSize.WithLabelValues(r.Method, route).Observe(float64(tracker.bytes))
		})
	}
}

func (m *HTTPMetrics) ObservePanic(r *http.Request) {
	if m == nil {
		m = DefaultHTTPMetrics
	}
	m.panicsTotal.WithLabelValues(r.Method, routeLabel(r)).Inc()
}
