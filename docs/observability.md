# Observability: logs, metrics, traces

Everything below works out of the box. Logs go to stdout, metrics are scraped from the meta server's `/metrics`, and tracing is off until you turn it on.

## Logs

Structured `slog`, one JSON object per line outside development (`LOG_FORMAT=text` for humans, `LOG_LEVEL=debug|info|warn|error`). Every line has `service` (`SERVICE_NAME`). One line per request when it completes:

```json
{"time":"2026-12-20T13:34:12.011-05:00","level":"INFO","msg":"request completed","service":"demo-go-app",
 "remote_addr":"127.0.0.1","proto":"HTTP/1.1","method":"GET","path":"/","pattern":"GET /{$}","status":200,
 "bytes":914,"latency_ms":0.066,"request_id":"95d2b04f11314fbd116a05f75c0940e7",
 "trace_id":"cbf68b9ce3ff1be012df59edd49b5788","span_id":"eb0d347f41f53f97"}
```

- `pattern` is the matched route (bounded cardinality); `path` is the raw path. The query string is never logged.
- `request_id` comes from the caller's `X-Request-Id` if it is short and safe, else it is generated; it is also returned in the response header.
- `trace_id` and `span_id` appear only when tracing is on. Paste the `trace_id` into your tracing backend to jump from a log line to the trace.
- Panics log `panic recovered` with the stack and request ID, then the request still gets its normal line with `status=500`.
- `/healthz`, `/readyz` and `/metrics` are not logged (the meta server has no request logging), and `/static/` is skipped.
- The `http.Server`'s own errors and anything that logs through `slog.Default()` use the same structured format.

In your own handlers, take a `*slog.Logger` in the constructor and use `logger.InfoContext(ctx, ...)`.

## Metrics

Prometheus text format at `http://<meta host>:8081/metrics` (bearer token if `META_AUTH_TOKEN` is set). The chart can create the ServiceMonitor (`metrics.serviceMonitor.enabled`).

| Metric | Type | Labels | What it tells you |
| --- | --- | --- | --- |
| `http_requests_total` | counter | method, route, status | How many requests came in, per route and status. |
| `http_request_duration_seconds` | histogram | method, route, status | Latency distribution. |
| `http_response_size_bytes` | histogram | method, route | Response body sizes. |
| `http_requests_in_flight` | gauge | | Concurrent requests right now. |
| `http_panics_total` | counter | method, route | Recovered handler panics. Should be 0. |
| `dependency_up` | gauge | dependency | 1 if the last check passed, else 0. Readiness does not follow it after startup, so alert on it. |
| `dependency_check_duration_seconds` | gauge | dependency | Duration of the last check. |
| `app_ready` | gauge | | 1 while listening and not shutting down. |
| `app_build_info` | gauge | version, commit, go_version | Always 1; the labels say what is running. |
| `go_*`, `process_*` | | | Go runtime and process stats (goroutines, GC, memory, CPU, open FDs, start time). |

`route` is the mux pattern (`GET /widgets/{id}`), never the raw path, so cardinality stays bounded; unmatched requests are `unmatched`. Management-plane traffic (probes, scrapes) is deliberately not counted.

Useful queries:

```promql
# requests per second, per route
sum by (route) (rate(http_requests_total[5m]))

# error ratio (5xx) for the whole service
sum(rate(http_requests_total{status=~"5.."}[5m])) / sum(rate(http_requests_total[5m]))

# p95 latency per route
histogram_quantile(0.95, sum by (le, route) (rate(http_request_duration_seconds_bucket[5m])))

# any panics, any pod not ready, any dependency down
increase(http_panics_total[10m]) > 0
app_ready == 0
dependency_up == 0

# which versions are running during a rollout
count by (version, commit) (app_build_info)
```

Adding your own metric: create it with `prometheus.NewCounterVec(...)` in the package that owns the behaviour, register it in `main.go` with `prometheus.MustRegister`, and keep label values bounded (never user IDs or raw paths).

## Tracing

Off by default: the spans are no-ops and cost almost nothing. It is configured with the standard OpenTelemetry environment variables, so it behaves the same in every service and every platform.

| Variable | Default | Meaning |
| --- | --- | --- |
| `OTEL_TRACES_EXPORTER` | `none` | `none` = off, `console` = print spans to stderr, `otlp` = send to a collector over OTLP/HTTP. |
| `OTEL_TRACES_SAMPLER_ARG` | `1` | Fraction of new traces recorded (0 to 1). A request that arrives with a sampling decision (`traceparent`) keeps it. |
| `OTEL_SDK_DISABLED` | `false` | `true` forces tracing off regardless of the exporter. |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | | Collector URL, for example `http://otel-collector.observability:4318`. Also `OTEL_EXPORTER_OTLP_HEADERS` etc. |
| `OTEL_RESOURCE_ATTRIBUTES` | | Extra resource attributes, for example `team=payments`. |

**Enable it locally:**

```sh
make run TRACES=console      # spans printed to stderr as JSON
curl localhost:8080/         # then look at the terminal
```

**Enable it in Kubernetes:** `config.tracing.exporter: otlp`, `config.tracing.sampleRatio: 0.1`, and `env.OTEL_EXPORTER_OTLP_ENDPOINT` in the chart values. **Disable it:** `exporter: none` (or `OTEL_SDK_DISABLED=true`).

What you get with no code: one server span per request, named after the route (`GET /widgets/{id}`) with `http.route`, method, status and size; incoming W3C `traceparent` is honoured so your spans join the caller's trace; service name, version and environment are on every span; `trace_id` is on the request log line. Probes and scrapes are not traced. Spans are flushed on graceful shutdown.

**Add your own spans** where the work is interesting (a downstream call, a heavy computation):

```go
ctx, span := otel.Tracer("widgets").Start(ctx, "price-lookup")
defer span.End()
```

**Propagate to downstream HTTP services** by wrapping the client transport, so they join the same trace:

```go
client := &http.Client{Transport: otelhttp.NewTransport(http.DefaultTransport), Timeout: 5 * time.Second}
```

<!-- >>> postgres -->
Postgres query spans are not included. If you want them, add `github.com/exaring/otelpgx` as a tracer on the pool config in `internal/deps/postgres`.
<!-- <<< postgres -->

## Alerts

The chart can ship a first set of alert rules: `metrics.prometheusRule.enabled: true` (needs the Prometheus Operator and the ServiceMonitor). They cover the 5xx ratio (`errorRatio`, default 5%), p99 latency (`latencySeconds`, default 1s), any recovered panic, `dependency_up == 0` for 5 minutes, and no pod ready for 10 minutes. Add routing labels with `alertLabels`. The thresholds are generic: tune them to your service's SLOs.

## Not included

Dashboards and SLO definitions are service-specific. Start from the queries above.
