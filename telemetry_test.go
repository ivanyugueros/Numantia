package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTelemetryNormalizesSensitivePaths(t *testing.T) {
	cases := map[string]string{
		"/":                               "/",
		"/healthz":                        "/healthz",
		"/github/webhook":                 "/github/webhook",
		"/api/v1/run":                     "/api/v1/run",
		"/api/v1/run/123":                 "/api/v1/run",
		"/api/v1/state":                   "/api/v1/state",
		"/api/v1/policy":                  "/api/v1/{operation}",
		"/api/v1/repositories/owner/repo": "/api/v1/{operation}",
		"/assets/dashboard.png":           "/{asset}",
	}
	for input, want := range cases {
		if got := routeName(input); got != want {
			t.Errorf("routeName(%q)=%q, want %q", input, got, want)
		}
	}
}

func TestTelemetryMetricsContainNoRequestSecrets(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	tel, err := newTelemetry()
	if err != nil {
		t.Fatal(err)
	}
	defer tel.shutdown(context.Background())
	const repo = "private-customer/repo-secret"
	const secret = "bearer-token-secret"
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnprocessableEntity) })
	handler := tel.middleware(next)
	req := httptest.NewRequest("POST", "/api/v1/run/91827?token=query-secret&repo="+repo, nil)
	req.Header.Set("Authorization", "Bearer "+secret)
	handler.ServeHTTP(httptest.NewRecorder(), req)
	response := httptest.NewRecorder()
	tel.handler().ServeHTTP(response, httptest.NewRequest("GET", "/metrics", nil))
	body := response.Body.String()
	if response.Code != 200 {
		t.Fatalf("metrics returned %d", response.Code)
	}
	for _, forbidden := range []string{repo, secret, "query-secret", "91827"} {
		if strings.Contains(body, forbidden) {
			t.Errorf("metrics leaked %q", forbidden)
		}
	}
	for _, want := range []string{"numantia_http_requests_total", "method=\"POST\"", "route=\"/api/v1/run\"", "status_class=\"4xx\"", "numantia_http_request_duration_seconds"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q", want)
		}
	}
}
