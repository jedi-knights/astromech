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
  <a href="#quick-start">Quick start</a> ·
  <a href="#common-jobs">Common jobs</a> ·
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

## Installation

### Homebrew (macOS and Linux)

```bash
brew install jedi-knights/tap/astromech
astromech -version
```

### Go toolchain

Needs Go 1.26+.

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

### Updating

Every merge to `main` that adds a feature or fix is released
automatically, and the Homebrew formula is updated with it.

```bash
# Homebrew
brew update && brew upgrade astromech

# Go toolchain: rerun the install
go install github.com/jedi-knights/astromech/cmd/astromech@latest

astromech -version   # confirm the new version
```

A running daemon keeps the old binary until you restart it (config
reloads don't pick up a new version). For the Homebrew service, that's
`brew services restart astromech`. What changed in each release is in
[`CHANGELOG.md`](CHANGELOG.md) and on the
[releases page](https://github.com/jedi-knights/astromech/releases). To
be notified of new releases, use **Watch → Custom → Releases** on the
GitHub repository.

## Quick start

Run astromech on your machine in about a minute. After installing:

**1. Write a config.** One job runs as soon as astromech starts; the
other runs every minute.

```bash
mkdir -p ~/.config/astromech
cat > ~/.config/astromech/crontab.yaml <<'EOF'
service: my-laptop
http_addr: "127.0.0.1:9464"
jobs:
  - name: hello
    schedule: "@reboot"      # runs once, as soon as astromech starts
    command: ["echo", "astromech is running"]
  - name: heartbeat
    schedule: "* * * * *"    # every minute
    command: ["date"]
EOF
```

**2. Run it.**

```bash
astromech -config ~/.config/astromech/crontab.yaml
```

Within a second you'll see JSON logs, including the `hello` job's
output:

```json
{"level":"INFO","msg":"astromech started","jobs":2,"service":"my-laptop"}
{"level":"INFO","msg":"job output","name":"hello","exit_code":0,"stdout":"astromech is running\n"}
```

Each run also prints its trace span as indented JSON. That's the
OpenTelemetry fallback when no collector is configured. Set
`OTEL_TRACES_EXPORTER=none` to turn it off, or
`OTEL_EXPORTER_OTLP_ENDPOINT` to send spans to a collector instead (see
[Observability](docs/observability.md)).

**3. Check it's healthy** from another terminal:

```bash
curl http://127.0.0.1:9464/healthz   # {"status":"ok"}
```

**4. Change it.** Edit `crontab.yaml` and save: astromech reloads it
within a minute, or right away with `pkill -HUP astromech`. A broken
edit is logged and the running config is kept.

**5. Stop it** with `Ctrl-C`. Running jobs get up to 30s to finish.

### Run it as a service

With Homebrew, `brew services` starts astromech now and at every login,
and restarts it if it exits. It loads every `*.yaml` file in
`$(brew --prefix)/etc/astromech`, like `/etc/cron.d`:

```bash
mkdir -p "$(brew --prefix)/etc/astromech"
cp ~/.config/astromech/crontab.yaml "$(brew --prefix)/etc/astromech/"
brew services start astromech
tail -f "$(brew --prefix)/var/log/astromech.log"   # its logs
brew services stop astromech
```

Edits to files in that directory are picked up without a restart.
After `brew upgrade astromech`, run `brew services restart astromech`
to switch to the new version. The service turns trace output off and
gives jobs Homebrew's `PATH` plus `/usr/local/bin`, so commands like
`brew` and Docker Desktop's `docker` resolve.

Without Homebrew, run it in the background with logs in a file:

```bash
OTEL_TRACES_EXPORTER=none nohup astromech -config ~/.config/astromech/crontab.yaml \
  >> ~/.config/astromech/astromech.log 2>&1 &
pkill -INT astromech   # stop it later
```

Now replace the sample jobs with your own: [Common jobs](#common-jobs)
has recipes to start from, and [Configuration](docs/configuration.md)
covers every option.

## Common jobs

Recipes to paste under `jobs:`. Jobs inherit astromech's environment,
so commands resolve on its `PATH`. `command` is run directly, not
through a shell: when you need pipes, redirects, `&&`, `$(...)`, or
`~`, wrap the line in `["sh", "-c", "..."]`.

**Prune dangling Docker resources** — stopped containers, unused
networks, dangling images, and build cache older than a day. Volumes
are left alone.

```yaml
  - name: docker-prune
    schedule: "0 3 * * *"          # daily at 03:00
    command: ["docker", "system", "prune", "--force", "--filter", "until=24h"]
    timeout: 10m
```

**Back up a Postgres database** to a dated, compressed file.

```yaml
  - name: backup-db
    schedule: "30 2 * * *"         # daily at 02:30
    command: ["sh", "-c", "pg_dump mydb | gzip > /backups/mydb-$(date +%F).sql.gz"]
    timeout: 30m
    policy: skip                   # never start a second dump over a slow one
```

**Delete old files** — temp uploads, logs, or the backups above.

```yaml
  - name: clean-backups
    schedule: "0 4 * * 0"          # Sundays at 04:00
    command: ["find", "/backups", "-name", "*.sql.gz", "-mtime", "+14", "-delete"]
```

**Ping an uptime monitor** so it alerts you if the machine, or
astromech, goes quiet.

```yaml
  - name: heartbeat
    schedule: "*/5 * * * *"        # every 5 minutes
    command: ["curl", "-fsS", "--retry", "3", "https://monitor.example.com/ping/<your-check-id>"]
    timeout: 30s
```

**Keep Homebrew up to date** on a Mac.

```yaml
  - name: brew-upgrade
    schedule: "0 9 * * 1"          # Mondays at 09:00
    command: ["sh", "-c", "brew update && brew upgrade && brew cleanup"]
    timeout: 30m
```

**Pull a Git checkout** — notes, dotfiles, or a config repo.

```yaml
  - name: pull-notes
    schedule: "0 * * * *"          # hourly
    command: ["git", "-C", "/Users/me/notes", "pull", "--ff-only"]
```

**Renew TLS certificates** twice a day, as Certbot recommends.

```yaml
  - name: renew-certs
    schedule: "17 */12 * * *"      # 00:17 and 12:17
    command: ["certbot", "renew", "--quiet"]
    timeout: 5m
```

Each job's output is logged as a `job output` record, at `ERROR` when it
exits non-zero, so failures show up wherever your logs go.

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
