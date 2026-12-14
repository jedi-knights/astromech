# Getting started

Run the astromech daemon against a YAML crontab in about five minutes.

**Next:** [Configuration](configuration.md) · **Back to:** [README](../README.md)

## 1. Install the binary

```bash
brew install jedi-knights/tap/astromech
# or
go install github.com/jedi-knights/astromech/cmd/astromech@latest
```

Prebuilt archives are also on the
[releases page](https://github.com/jedi-knights/astromech/releases).

From a checkout, `make build` writes `./bin/astromech` instead.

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

- `-config` is required. It takes one file, or a directory of them; see [Config directory](configuration.md#config-directory).
- `-http-addr` is optional. With it, `/healthz` and `/metrics` are
  served on that address. It overrides `http_addr` in the config file;
  with neither set there is no HTTP listener.

From a checkout, `make run-example` runs the daemon against
[`examples/crontab.yaml`](../examples/crontab.yaml).

## 4. Change it

Edit the config while astromech runs. It reloads within a minute, or
immediately on `SIGHUP`. A broken edit is rejected and the old config keeps
running. See [Reloading](configuration.md#reloading).

## 5. Stop it

`SIGINT` or `SIGTERM` stops scheduling new runs, then waits up to
`stop_wait` (default `30s`) for in-flight jobs to finish before
exiting.

## 6. Keep it running

With Homebrew, `brew services start astromech` runs it now and at every
login, loading the config files in `$(brew --prefix)/etc/astromech`. See
[Run it as a service](../README.md#run-it-as-a-service).
