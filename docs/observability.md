# Observability

What astromech emits and where to find it. Telemetry is
OpenTelemetry-first.

**On this page:** [Endpoints](#endpoints) · [Metrics](#metrics) · [Traces](#traces) · [Logs](#logs) · [Custom hooks](#custom-hooks)

## Endpoints

Served only when a listen address is set — `http_addr` in the config
file, or the `-http-addr` flag (which wins if both are set):

| Path       | Purpose                                                              |
| ---------- | -------------------------------------------------------------------- |
| `/healthz` | Liveness — `200` while the process is up.                            |
| `/metrics` | Prometheus scrape: OTEL metrics plus Go runtime collectors.          |

## Metrics

All metrics carry a `job` attribute.

| Metric                       | Type      | Meaning                            |
| ---------------------------- | --------- | ---------------------------------- |
| `astromech.jobs.started`     | counter   | Runs started                       |
| `astromech.jobs.completed`   | counter   | Runs that returned without error   |
| `astromech.jobs.failed`      | counter   | Runs that returned an error        |
| `astromech.jobs.duration_ms` | histogram | Per-run wall-clock duration        |

## Traces

Every run is a span named `astromech.job.run` with `job` and
`entry_id` attributes. Errors are recorded on the span.

Export is configured with the standard `OTEL_*` environment
variables, via `go-platform/otel`. With no `OTEL_EXPORTER_OTLP_ENDPOINT`,
each span is printed to stdout as indented JSON, which is handy when
trying astromech out and noisy afterwards.

To turn traces off, set `OTEL_TRACES_EXPORTER=none`:

```bash
OTEL_TRACES_EXPORTER=none astromech -config ~/.config/astromech/crontab.yaml
```

Metrics, `/metrics`, and the JSON logs are unaffected.

## Logs

The daemon logs JSON to stdout via `log/slog` at `info` level.

## Custom hooks

Library users on a different stack can implement `cron.Hook`
(`OnStart` / `OnDone`) and pass it with `cron.WithHook`. The OTEL
implementation in
[`internal/observability/hook.go`](../internal/observability/hook.go)
is the reference.
