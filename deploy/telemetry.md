# Metrics and traces

> Development preview. Build from this branch to use this feature. The v0.3.1 image predates it.

Telemetry is optional. Numantia exports Prometheus metrics from a bearer-protected `/metrics` endpoint on the main listener and can export sampled traces using OTLP over HTTPS. Keep the listener private or place it behind an authenticated proxy. Set `METRICS_TOKEN` to a separate random value of at least 24 characters. Requests to `/metrics` require `Authorization: Bearer $METRICS_TOKEN`. Without this value the endpoint is disabled.

Scrape `/metrics` with Prometheus and configure its Authorization bearer token from a secret manager. Available metrics include request count by normalized route, HTTP method and status class, request duration by route and method, in-flight requests, and Go process/runtime metrics. Route labels are normalized and never include repository, PR number, URL query, token, or source code. Avoid public exposure.

Set `OTEL_EXPORTER_OTLP_ENDPOINT` to an HTTPS OTLP HTTP traces endpoint. Standard OpenTelemetry exporter authentication headers and TLS environment settings are supported. Tracing is disabled by default. Set `OTEL_TRACES_SAMPLER_ARG` to a fraction from `0` to `1`, default `0.1`. Traces include HTTP method, normalized route, response status and duration. They do not record request bodies, URL query strings, repository names, pull request identifiers or authorization headers. Restrict collector access and follow its retention policy.

Scrape with a Prometheus bearer token and send traces to an OTLP-compatible collector such as the OpenTelemetry Collector. In Kubernetes, keep `/metrics` on a private ServiceMonitor or scrape network and manage the bearer token through Kubernetes Secrets. See the [deployment guide](README.md).
