package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

type telemetry struct {
	registry *prometheus.Registry
	requests *prometheus.CounterVec
	latency  *prometheus.HistogramVec
	active   prometheus.Gauge
	tracer   trace.Tracer
	provider *sdktrace.TracerProvider
}

func newTelemetry() (*telemetry, error) {
	t := &telemetry{registry: prometheus.NewRegistry()}
	t.requests = prometheus.NewCounterVec(prometheus.CounterOpts{Namespace: "numantia", Name: "http_requests_total", Help: "HTTP requests by route and status class."}, []string{"method", "route", "status_class"})
	t.latency = prometheus.NewHistogramVec(prometheus.HistogramOpts{Namespace: "numantia", Name: "http_request_duration_seconds", Help: "HTTP request duration by route.", Buckets: prometheus.DefBuckets}, []string{"method", "route"})
	t.active = prometheus.NewGauge(prometheus.GaugeOpts{Namespace: "numantia", Name: "http_requests_in_flight", Help: "HTTP requests currently being handled."})
	for _, c := range []prometheus.Collector{t.requests, t.latency, t.active, prometheus.NewGoCollector(), prometheus.NewProcessCollector(prometheus.ProcessCollectorOpts{})} {
		if err := t.registry.Register(c); err != nil {
			return nil, err
		}
	}
	endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")
	if endpoint != "" {
		exp, err := otlptracehttp.New(context.Background())
		if err != nil {
			return nil, err
		}
		t.provider = sdktrace.NewTracerProvider(sdktrace.WithBatcher(exp), sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(sampleRatio()))), sdktrace.WithResource(serviceResource()))

	} else {
		t.provider = sdktrace.NewTracerProvider(sdktrace.WithSampler(sdktrace.NeverSample()))
	}
	t.tracer = t.provider.Tracer("github.com/ivanyugueros/Numantia")
	return t, nil
}
func sampleRatio() float64 {
	v, e := strconv.ParseFloat(os.Getenv("OTEL_TRACES_SAMPLER_ARG"), 64)
	if e != nil || v < 0 || v > 1 {
		return .1
	}
	return v
}
func serviceResource() *resource.Resource {
	r, _ := resource.New(context.Background(), resource.WithAttributes(attribute.String("service.name", "numantia")))
	return r
}
func (t *telemetry) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		t.active.Inc()
		defer t.active.Dec()
		route := routeName(r.URL.Path)
		method := r.Method
		switch method {
		case "GET", "POST", "PUT", "DELETE", "PATCH", "HEAD", "OPTIONS":
		default:
			method = "OTHER"
		}
		ctx, span := t.tracer.Start(r.Context(), method+" "+route, trace.WithAttributes(attribute.String("http.request.method", method), attribute.String("http.route", route)))
		defer span.End()
		rw := &statusWriter{ResponseWriter: w, status: 200}
		next.ServeHTTP(rw, r.WithContext(ctx))
		class := strconv.Itoa(rw.status/100) + "xx"
		t.requests.WithLabelValues(method, route, class).Inc()
		t.latency.WithLabelValues(method, route).Observe(time.Since(started).Seconds())
		span.SetAttributes(attribute.Int("http.response.status_code", rw.status))
	})
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *statusWriter) WriteHeader(code int)        { w.status = code; w.ResponseWriter.WriteHeader(code) }
func routeName(p string) string {
	switch p {
	case "/", "/healthz", "/github/webhook", "/api/v1/run", "/api/v1/state":
		return p
	}
	if strings.HasPrefix(p, "/api/v1/run/") {
		return "/api/v1/run"
	}
	if strings.HasPrefix(p, "/api/v1/") {
		return "/api/v1/{operation}"
	}
	return "/{asset}"
}
func (t *telemetry) handler() http.Handler {
	return promhttp.HandlerFor(t.registry, promhttp.HandlerOpts{EnableOpenMetrics: true})
}
func (t *telemetry) shutdown(ctx context.Context) error {
	if t.provider == nil {
		return errors.New("telemetry provider unavailable")
	}
	return t.provider.Shutdown(ctx)
}
