# astromech

A Linux-cron-compatible job scheduler for Go — usable as a library or as a YAML-driven daemon.

[![CI](https://github.com/jedi-knights/astromech/actions/workflows/ci.yml/badge.svg)](https://github.com/jedi-knights/astromech/actions/workflows/ci.yml)
[![Release](https://github.com/jedi-knights/astromech/actions/workflows/release.yml/badge.svg)](https://github.com/jedi-knights/astromech/actions/workflows/release.yml)
[![GoReleaser](https://github.com/jedi-knights/astromech/actions/workflows/goreleaser.yml/badge.svg)](https://github.com/jedi-knights/astromech/actions/workflows/goreleaser.yml)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](LICENSE)

> The astromech droid of your deployment — runs the maintenance
> while you fly the ship.

## Table of contents

- [Overview](#overview)
- [Features](#features)
- [Requirements](#requirements)
- [Installation](#installation)
- [Usage](#usage)
- [Examples](#examples)
- [Configuration](#configuration)
- [Documentation](#documentation)
- [Development](#development)
- [Contributing](#contributing)
- [License](#license)

## Overview

If you have ever written a line in `/etc/crontab`, you already know
astromech's schedule syntax: `*/15 * * * *` means the same thing here.

The gap is where that crontab runs. A container image on Fly or
Kubernetes has no cron daemon, systemd timers aren't part of the
runtime, and CI-hosted cron drifts by minutes. Rolling your own means
parsing cron(5) correctly (including the Vixie day-of-month /
day-of-week quirk), handling timezones, killing jobs that hang,
deciding what happens when a run overlaps the next one, draining
cleanly on `SIGTERM`, and wiring metrics and traces.

astromech does all of that from one YAML file:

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

- cron(5) schedules, including named months/days and `@hourly`-style aliases
- Vixie DoM/DoW semantics — `30 4 1,15 * 5` fires on the 1st, the 15th, *and* Fridays
- Per-job timeout, timezone, environment, and overlap policy
- `command` is an argv list — no shell is ever invoked for you
- OpenTelemetry traces and metrics, plus `/healthz` and Prometheus `/metrics`
- Library package `pkg/cron` with a one-method `Schedule` seam

## Requirements

- Go 1.26+

## Installation

```bash
# Library
go get github.com/jedi-knights/astromech

# Daemon, Homebrew (macOS and Linux)
brew install jedi-knights/tap/astromech

# Daemon, Go toolchain
go install github.com/jedi-knights/astromech/cmd/astromech@latest

# Daemon, from a checkout
task build   # produces ./bin/astromech
```

Prebuilt archives for Linux, macOS, and Windows are attached to each
[GitHub release](https://github.com/jedi-knights/astromech/releases).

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
| `-config`    | (required) | Path to the YAML crontab                             |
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

## Development

```bash
task          # lint + test
task test     # go test -race ./...
task test:cover
task lint     # golangci-lint
task run:example   # run the daemon against examples/crontab.yaml
```

## Contributing

Open an issue or pull request on
[GitHub](https://github.com/jedi-knights/astromech). Use
Conventional Commits for commit messages.

## License

MIT — see [`LICENSE`](LICENSE).
