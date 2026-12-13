# Getting started

Run the astromech daemon against a YAML crontab in about five minutes.

**Next:** [Configuration](configuration.md) · **Back to:** [README](../README.md)

## 1. Build the binary

The daemon currently needs [`go-platform`](https://github.com/jedi-knights/go-platform)
cloned next to this repository (see [Requirements](../README.md#requirements)).

```bash
task build        # writes ./bin/astromech
```

## 2. Write a crontab

```yaml
# /etc/astromech.yaml
service: astromech-example   # names the daemon in logs and OTEL
timezone: UTC
jobs:
  - name: hourly-roster
    schedule: "@hourly"
    command: ["/usr/local/bin/refresh", "--sport", "wsoc"]
    timeout: 5m
```

`service` and at least one job are required. Each job needs `name`,
`schedule`, and `command`. The file is validated at startup — a bad
schedule, duplicate name, or unknown timezone stops the daemon with
an error naming the job.

## 3. Run it

```bash
./bin/astromech -config /etc/astromech.yaml -http-addr :9464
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
