# Configuration

Every field in the astromech YAML file, its default, and how
overlapping runs are handled. For the `schedule` syntax itself, see
[Schedules](schedules.md).

**On this page:** [File fields](#file-fields) · [Job fields](#job-fields) · [Overlap policies](#overlap-policies) · [Environment](#environment) · [Timezones](#timezones) · [Config directory](#config-directory)

## File fields

| Field       | Required | Default | Notes                                                   |
| ----------- | -------- | ------- | ------------------------------------------------------- |
| `service`   | yes      | —       | Daemon name in logs and OTEL `service.name`.            |
| `jobs`      | yes      | —       | List of jobs; must not be empty.                        |
| `timezone`  | no       | `UTC`   | IANA zone used by any job without its own `timezone`.   |
| `stop_wait` | no       | `30s`   | How long shutdown waits for in-flight jobs.             |
| `http_addr` | no       | —       | Listen address for `/healthz` and `/metrics`. `-http-addr` overrides it. Unset = no listener. |

## Job fields

| Field      | Required | Default    | Notes                                                         |
| ---------- | -------- | ---------- | ------------------------------------------------------------- |
| `name`     | yes      | —          | Unique within the file. Appears in logs, metrics, and spans.  |
| `schedule` | yes      | —          | cron(5) expression or alias, including `@reboot`. See [Schedules](schedules.md). |
| `command`  | yes      | —          | Argv list, never a shell string. See below.                   |
| `env`      | no       | `{}`       | Added on top of the daemon's environment. See below.          |
| `timeout`  | no       | none       | Per-run limit (e.g. `30s`, `5m`). On expiry the run is killed. |
| `timezone` | no       | file-level | IANA zone, e.g. `America/New_York`.                           |
| `enabled`  | no       | `true`     | `false` keeps the job in the file but never schedules it.     |
| `policy`   | no       | `skip`     | `skip`, `delay`, or `allow`. See below.                       |

### `command` is argv, not a shell string

astromech never invokes a shell for you, so user-controlled values
can't become shell injection. If you need pipes or globs, call the
shell explicitly:

```yaml
command: ["sh", "-c", "pg_dump mydb | gzip > /backups/db.gz"]
```

## Overlap policies

What happens when a job is due but its previous run hasn't finished:

| Policy  | Behavior                                                       | Use for                      |
| ------- | -------------------------------------------------------------- | ---------------------------- |
| `skip`  | Drop the new fire. **Default.**                                | Idempotent polls and refreshes |
| `delay` | Queue the fire; run it when the previous run finishes.         | Strictly sequential work     |
| `allow` | Start concurrently.                                            | Truly reentrant work only    |

`skip` is the default because scheduled polls are usually idempotent,
and two copies running at once is a latent bug.

## Environment

Each job runs with the daemon's full environment plus its `env` map.
A key in `env` replaces the inherited value; it is never appended to.

```yaml
env:
  REFRESH_LOG_LEVEL: info
```

There is no file-level `env`. Classic crontab `PATH=` / `MAILTO=`
lines become per-job `env` entries (or the daemon's own environment).

## Timezones

A job's schedule is evaluated in, in order of precedence:

1. the job's `timezone`
2. the file's `timezone`
3. UTC

## Config directory

Point `-config` at a directory to split jobs across files, the way cron
reads `/etc/cron.d`. Each team or package can own its own file.

```text
/etc/astromech/
├── 00-daemon.yaml   # service, http_addr, stop_wait, plus any jobs
├── billing.yaml     # jobs only
└── reports.yml      # jobs only
```

- Every `*.yaml` and `*.yml` file directly in the directory is loaded, in
  file-name order. Subdirectories, dotfiles, and other extensions are
  ignored.
- The daemon settings `service`, `http_addr`, and `stop_wait` may be set in
  **one** file only. `service` is required in exactly one.
- A file's `timezone` is the default for that file's jobs only.
- Job names must be unique across all files; a duplicate is reported with
  both file names.
