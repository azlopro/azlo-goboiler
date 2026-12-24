package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

var requestDuration = promauto.NewHistogramVec(prometheus.HistogramOpts{
	Name:    "http_request_duration_seconds",
	Help:    "Request latency by route, method and status code.",
	Buckets: prometheus.DefBuckets,
}, []string{"route", "method", "code"})

// Start these at zero. Prometheus cannot see the first jump of a counter that did
// not exist before, so the alert for many failed logins would miss an attack.
func init() {
	for _, code := range []string{"401", "429"} {
		requestDuration.WithLabelValues("/auth/login", http.MethodPost, code)
	}
}

// Metrics records how long each request took. Labels only hold known values:
// the route template instead of the path, and "other" for unusual methods, as
// clients could otherwise create an endless number of metrics.
func Metrics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		wrapped := &responseWriter{ResponseWriter: w, statusCode: http.StatusOK}
		next.ServeHTTP(wrapped, r)

		route := "unmatched"
		if current := mux.CurrentRoute(r); current != nil {
			if template, err := current.GetPathTemplate(); err == nil {
				route = template
			}
		}
		method := r.Method
		switch method {
		case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut,
			http.MethodPatch, http.MethodDelete, http.MethodOptions:
		default:
			method = "other"
		}
		requestDuration.WithLabelValues(route, method, strconv.Itoa(wrapped.statusCode)).
			Observe(time.Since(start).Seconds())
	})
}
