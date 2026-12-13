# Getting started

Run the astromech daemon against a YAML crontab in about five minutes.

**Next:** [Configuration](configuration.md) · **Back to:** [README](../README.md)

## 1. Install the binary

astromech is a private module, so set `GOPRIVATE` to fetch it
directly from GitHub with your git credentials (see
[Installation](../README.md#installation)):

```bash
export GOPRIVATE=github.com/jedi-knights/astromech
go install github.com/jedi-knights/astromech/cmd/astromech@latest
```

From a checkout, `task build` writes `./bin/astromech` instead.

## 2. Write a crontab

```yaml
# /etc/astromech.yaml
service: astromech-example   # names the daemon in logs and OTEL
timezone: UTC
jobs:
  - name: hourly-report
    schedule: "@hourly"
    command: ["/usr/local/bin/build-report", "--format", "csv"]
    timeout: 5m
```

`service` and at least one job are required. Each job needs `name`,
`schedule`, and `command`. The file is validated at startup — a bad
schedule, duplicate name, or unknown timezone stops the daemon with
an error naming the job.

## 3. Run it

```bash
astromech -config /etc/astromech.yaml -http-addr :9464
```

- `-config` is required.
- `-http-addr` is optional. With it, `/healthz` and `/metrics` are
  served on that address. It overrides `http_addr` in the config file;
  with neither set there is no HTTP listener.

From a checkout, `task run:example` runs the daemon against
[`examples/crontab.yaml`](../examples/crontab.yaml).

## 4. Stop it

`SIGINT` or `SIGTERM` stops scheduling new runs, then waits up to
`stop_wait` (default `30s`) for in-flight jobs to finish before
exiting.
