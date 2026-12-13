# astromech

> The astromech droid of your deployment — runs the maintenance
> while you fly the ship.

A Linux-cron-compatible job scheduler for Go — library + daemon.
Keeps cron(5) semantics (including the Vixie DoM/DoW quirk) and
replaces `/etc/crontab` with a YAML form that carries timeouts,
timezones, an overlap policy, and first-class OpenTelemetry.

<p align="center">
  <a href="#install">Install</a> · <a href="#daemon-quick-start">Daemon</a> · <a href="#library">Library</a> · <a href="#observability">Observability</a> · <a href="#crontab-format">Format</a> · <a href="#why-not-x">Why</a>
</p>

---

## Install

```sh
# Binary
go install github.com/jedi-knights/astromech/cmd/astromech@latest

# Library
go get github.com/jedi-knights/astromech
```

Go 1.26+.

## Daemon quick start

```sh
astromech -config /etc/astromech.yaml -http-addr :9464
```

Minimal config — see [`examples/crontab.yaml`](examples/crontab.yaml)
for a full one:

```yaml
service: astromech-example
timezone: UTC
jobs:
  - name: hourly-roster
    schedule: "@hourly"
    command: ["/usr/local/bin/refresh", "--sport", "wsoc"]
    timeout: 5m
```

`-http-addr` exposes `/healthz` and `/metrics` on the given address.
Omit it to run with no HTTP surface (fine for a worker-only
deployment).

Shutdown: `SIGTERM` triggers graceful drain — the scheduler stops
accepting new fires and waits up to `stop_wait` (default 30s) for
in-flight jobs to finish.

## Library

The scheduler is usable without the daemon — the YAML and the
executor live in `internal/`, deliberately, so a Go consumer uses
`pkg/cron` directly:

```go
sched := cron.New(
    cron.WithLogger(slog.Default()),
    cron.WithChain(cron.NewChain(cron.Recover(slog.Default()))),
)
_, err := sched.Add("tick", "*/5 * * * *", cron.JobFunc(func(ctx context.Context) error {
    // do work; honour ctx.Done()
    return nil
}))
if err != nil { ... }
sched.Start()
defer sched.Stop(context.Background())
```

Key types:

- `cron.Schedule` — `Next(time.Time) time.Time`. The whole seam for
  a non-cron schedule.
- `cron.Job` / `cron.JobFunc` — unit of work. Honour `ctx`.
- `cron.Hook` — observability seam; see
  [`internal/observability`](internal/observability/hook.go) for
  the OTEL wiring and provide your own if you run on a different
  stack.

## Observability

OTEL-first. With `-http-addr` set, astromech exposes:

- `/healthz` — liveness. 200 while the process is up.
- `/metrics` — Prometheus endpoint carrying both OTEL metrics and
  the Go runtime collectors from `go-platform/otel`.

Metrics (all tagged with `job`):

| Metric                    | Type      | Meaning                                  |
| ------------------------- | --------- | ---------------------------------------- |
| `astromech.jobs.started`     | counter   | Fires started.                           |
| `astromech.jobs.completed`   | counter   | Fires that returned without error.       |
| `astromech.jobs.failed`      | counter   | Fires that returned an error.            |
| `astromech.jobs.duration_ms` | histogram | Per-fire wall-clock duration.            |

Every fire is a span named `astromech.job.run` with attributes for the
job name and entry ID. Errors are recorded on the span.

Traces/logs export via the standard OTEL env vars — see
`go-platform/otel` docs.

## Crontab format

Schedule compatibility, per-job fields, and overlap policies are
documented in [`docs/CRONTAB.md`](docs/CRONTAB.md). The short
version:

- Schedule = cron(5) + Vixie keyword aliases.
- `command` is argv, never a shell string.
- `policy: skip|delay|allow` controls overlapping fires. Default
  `skip`.
- `@reboot` is intentionally not supported.

## Why not X

- **robfig/cron** — great library, good architectural inspiration
  (bit-set fields, single central timer, Chain middleware). astromech
  takes those and adds first-class OTEL, YAML daemon mode, per-job
  timeout + overlap policy, and a context-carrying `Job` interface.
- **systemd timers** — correct for OS-local daemons; astromech is
  correct for processes you deploy by image (Fly, container, k8s)
  where systemd is not part of the runtime.
- **GitHub Actions cron** — fine when minute-level drift and
  per-run runner cost are acceptable. astromech runs in-process at
  zero per-tick overhead and is predictable to the second.
