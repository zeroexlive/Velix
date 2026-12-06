package web

import (
	"fmt"
	"net/http"
	"sort"
	"sync"
	"time"
)

// metrics is a bounded-cardinality Prometheus text exporter: labels are
// route pattern (from the mux, never raw paths) and status class only.
type metrics struct {
	mu       sync.Mutex
	requests map[string]uint64
	latency  map[string]*histogram
}

type histogram struct {
	buckets [6]uint64 // <=5ms,25,100,500,2000,+Inf (cumulative on export)
	sumMs   float64
	count   uint64
}

var bucketBoundsMs = []float64{5, 25, 100, 500, 2000}

func newMetrics() *metrics {
	return &metrics{requests: map[string]uint64{}, latency: map[string]*histogram{}}
}

func (m *metrics) observe(route string, status int, d time.Duration) {
	class := fmt.Sprintf("%dxx", status/100)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.requests[route+"|"+class]++
	h, ok := m.latency[route]
	if !ok {
		h = &histogram{}
		m.latency[route] = h
	}
	ms := float64(d) / float64(time.Millisecond)
	h.sumMs += ms
	h.count++
	placed := false
	for i, bound := range bucketBoundsMs {
		if ms <= bound {
			h.buckets[i]++
			placed = true
			break
		}
	}
	if !placed {
		h.buckets[5]++
	}
}

func (s *Server) metricsHandler(w http.ResponseWriter, r *http.Request) {
	s.metrics.mu.Lock()
	defer s.metrics.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	fmt.Fprintln(w, "# HELP velix_http_requests_total HTTP requests by route pattern and status class.")
	fmt.Fprintln(w, "# TYPE velix_http_requests_total counter")
	keys := make([]string, 0, len(s.metrics.requests))
	for k := range s.metrics.requests {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		route, class := k, ""
		for i := len(k) - 1; i >= 0; i-- {
			if k[i] == '|' {
				route, class = k[:i], k[i+1:]
				break
			}
		}
		fmt.Fprintf(w, "velix_http_requests_total{route=%q,status_class=%q} %d\n", route, class, s.metrics.requests[k])
	}
	fmt.Fprintln(w, "# HELP velix_http_request_duration_ms HTTP request latency.")
	fmt.Fprintln(w, "# TYPE velix_http_request_duration_ms histogram")
	routes := make([]string, 0, len(s.metrics.latency))
	for k := range s.metrics.latency {
		routes = append(routes, k)
	}
	sort.Strings(routes)
	for _, route := range routes {
		h := s.metrics.latency[route]
		var cum uint64
		for i, bound := range bucketBoundsMs {
			cum += h.buckets[i]
			fmt.Fprintf(w, "velix_http_request_duration_ms_bucket{route=%q,le=%q} %d\n", route, fmt.Sprint(bound), cum)
		}
		cum += h.buckets[5]
		fmt.Fprintf(w, "velix_http_request_duration_ms_bucket{route=%q,le=\"+Inf\"} %d\n", route, cum)
		fmt.Fprintf(w, "velix_http_request_duration_ms_sum{route=%q} %f\n", route, h.sumMs)
		fmt.Fprintf(w, "velix_http_request_duration_ms_count{route=%q} %d\n", route, h.count)
	}
	fmt.Fprintln(w, "# HELP velix_trade_ready Whether trading is enabled (0 in Phase 1).")
	fmt.Fprintln(w, "# TYPE velix_trade_ready gauge")
	fmt.Fprintln(w, "velix_trade_ready 0")
}
