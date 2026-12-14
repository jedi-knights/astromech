# astromech

Run cron jobs where there is no cron — in a container, on a platform like Fly.io, or inside your own Go service.

[![CI](https://github.com/jedi-knights/astromech/actions/workflows/ci.yml/badge.svg)](https://github.com/jedi-knights/astromech/actions/workflows/ci.yml)
[![Release](https://github.com/jedi-knights/astromech/actions/workflows/release.yml/badge.svg)](https://github.com/jedi-knights/astromech/actions/workflows/release.yml)
[![GoReleaser](https://github.com/jedi-knights/astromech/actions/workflows/goreleaser.yml/badge.svg)](https://github.com/jedi-knights/astromech/actions/workflows/goreleaser.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> The astromech droid of your deployment — runs the maintenance
> while you fly the ship.

<p align="center">
  <a href="#installation">Installation</a> ·
  <a href="#usage">Usage</a> ·
  <a href="#examples">Examples</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#documentation">Documentation</a>
</p>

## Overview

Most services have work that runs on a schedule: a nightly database
backup, a cache warm-up every 15 minutes, an hourly report, a weekly
cleanup. For decades that meant a line in `/etc/crontab`. But a lot of
software no longer runs on a machine with cron. A container image has
no cron daemon or systemd. Kubernetes CronJobs start a fresh pod for
every run. GitHub Actions schedules routinely start minutes late, and a
cloud scheduler is one more system to configure, pay for, and monitor.

The usual workarounds are fiddlier than they look. Installing cron in
the image means running a supervisor next to it, and classic cron
starts jobs with a stripped environment and mails their output instead
of writing it to your logs. Writing a ticker loop in your service means
parsing cron syntax correctly (including the rule for when both
day-of-month and day-of-week are set), honouring timezones, killing
jobs that hang, deciding what happens when a run overlaps the next one,
draining cleanly on `SIGTERM`, and exporting metrics so you can tell
the job actually ran.

astromech is that scheduler, already built. Run it as a single binary
next to your app, or import `pkg/cron` into your Go service. Jobs use
the crontab syntax you already know — `*/15 * * * *` means the same
thing here — described in one YAML file:

```yaml
service: nightly-maintenance
jobs:
  - name: hourly-report
    schedule: "@hourly"
    command: ["/usr/local/bin/build-report", "--format", "csv"]
    timeout: 5m
```

That file buys you a per-run timeout, overlap protection (`skip` by
default), a graceful 30s drain on shutdown, and an OpenTelemetry span
plus metrics for every run.

## Features

- cron(5) schedules, including named months/days, `@hourly`-style aliases, and `@reboot`
- Vixie DoM/DoW semantics — `30 4 1,15 * 5` fires on the 1st, the 15th, *and* Fridays
- Per-job timeout, timezone, environment, and overlap policy
- `command` is an argv list — no shell is ever invoked for you
- Reloads the config when it changes or on `SIGHUP`, without interrupting running jobs
- OpenTelemetry traces and metrics, plus `/healthz` and Prometheus `/metrics`
- Library package `pkg/cron` with a one-method `Schedule` seam

## Requirements

- Go 1.26+

## Installation

### Homebrew (macOS and Linux)

```bash
brew install jedi-knights/tap/astromech
```

### Go toolchain

```bash
go install github.com/jedi-knights/astromech/cmd/astromech@latest
```

### Prebuilt binaries

Archives for Linux, macOS, and Windows are attached to each
[GitHub release](https://github.com/jedi-knights/astromech/releases).

### Library

To embed the scheduler in your own Go service instead of running the
daemon:

```bash
go get github.com/jedi-knights/astromech
```

To build the daemon from a checkout, run `make build` (writes
`./bin/astromech`).

## Usage

```bash
astromech -config /etc/astromech.yaml -http-addr :9464
```

Logs are JSON on stdout. `SIGINT` or `SIGTERM` stops new runs and
waits up to `stop_wait` (default `30s`) for in-flight jobs.

Full walkthrough: [Getting started](docs/getting-started.md).

## Examples

**Run in a business timezone.** Schedules are evaluated in the job's
`timezone`, falling back to the file's, then UTC.

```yaml
  - name: warm-cache
    schedule: "*/15 8-17 * * 1-5"   # every 15 min, weekday business hours
    timezone: America/New_York
    command: ["curl", "-fsS", "-X", "POST", "http://localhost:8080/cache/warm"]
    timeout: 1m
```

**Strictly sequential work.** `policy: delay` queues an overlapping
fire instead of dropping it — right for a migration applier.

```yaml
  - name: apply-migrations
    schedule: "*/5 * * * *"
    command: ["/usr/local/bin/migrate", "up"]
    policy: delay
```

**Embed in your own Go service** — no YAML, no daemon:

```go
sched := cron.New(cron.WithLogger(slog.Default()))
_, err := sched.Add("tick", "*/5 * * * *", cron.JobFunc(func(ctx context.Context) error {
    return nil // honour ctx.Done()
}))
```

More in [`examples/crontab.yaml`](examples/crontab.yaml) and the
[library guide](docs/library.md).

## Configuration

| Flag         | Default    | Meaning                                              |
| ------------ | ---------- | ---------------------------------------------------- |
| `-config`    | (required) | YAML crontab file, or a directory of them (like `/etc/cron.d`) |
| `-version`   | —          | Print the version and exit                           |
| `-http-addr` | `http_addr` | Listen address for `/healthz` and `/metrics`; overrides the config's `http_addr`. Neither set = no listener |

Every YAML field is documented in [Configuration](docs/configuration.md).

## Documentation

Each page covers one topic and is short enough to read in one sitting.

| Page                                         | Read it when you want to…                            |
| -------------------------------------------- | ---------------------------------------------------- |
| [Getting started](docs/getting-started.md)   | Run the daemon for the first time                    |
| [Configuration](docs/configuration.md)       | Look up a YAML field, default, or overlap policy     |
| [Schedules](docs/schedules.md)               | Write or debug a schedule expression                 |
| [Library](docs/library.md)                   | Use `pkg/cron` directly from Go                      |
| [Observability](docs/observability.md)       | Find a metric, span, or health endpoint              |
| [Comparison](docs/comparison.md)             | Decide between astromech, robfig/cron, systemd, GHA  |
| [Migrating from cron](docs/migrating-from-cron.md) | Convert an existing crontab with `astromech convert` |

## Development

```bash
make              # lint + test
make test         # go test -race ./...
make test-cover   # tests with a coverage summary
make lint         # golangci-lint
make run-example  # run the daemon against examples/crontab.yaml
make help         # list all targets
```

## Contributing

Open an issue or pull request on
[GitHub](https://github.com/jedi-knights/astromech). Use
Conventional Commits for commit messages.

## License

MIT — see [`LICENSE`](LICENSE).
