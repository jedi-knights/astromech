# astromech crontab format

astromech reads a YAML file at startup. The format is deliberately a
superset of cron(5) in **what it accepts for the schedule field**,
and an explicit replacement for `/etc/crontab` in **how jobs are
described**. The latter makes argv explicit (no shell), carries
per-job timeouts, and names an overlap policy.

<p align="center">
  <a href="#schedule-field">Schedule</a> · <a href="#job-fields">Job fields</a> · <a href="#policies">Policies</a> · <a href="#compat">Compatibility</a>
</p>

## Schedule field

Five whitespace-separated fields, or a keyword alias.

```
<minute> <hour> <day-of-month> <month> <day-of-week>
```

| Field         | Range         | Named values                  |
| ------------- | ------------- | ----------------------------- |
| minute        | 0-59          | —                             |
| hour          | 0-23          | —                             |
| day-of-month  | 1-31          | —                             |
| month         | 1-12          | JAN FEB MAR … DEC             |
| day-of-week   | 0-6 (0=Sun)   | SUN MON TUE WED THU FRI SAT   |

Day-of-week also accepts `7` as a synonym for Sunday, matching
Vixie cron.

### Expression forms per field

- `*` — every value in range
- `N` — exact
- `N-M` — inclusive range (lo ≤ hi)
- `N,M,O` — comma list (each term can itself be a range or step)
- `*/S` — every S starting at the field minimum
- `N-M/S` — every S within the range
- `N/S` — every S starting at N (e.g. `0/15` on minutes → 0,15,30,45)

### Keyword aliases

| Alias                   | Equivalent     |
| ----------------------- | -------------- |
| `@yearly` / `@annually` | `0 0 1 1 *`    |
| `@monthly`              | `0 0 1 * *`    |
| `@weekly`               | `0 0 * * 0`    |
| `@daily` / `@midnight`  | `0 0 * * *`    |
| `@hourly`               | `0 * * * *`    |

`@reboot` is **not** supported — it is a daemon-startup hook, not a
time-based schedule. Use a systemd `After=` unit or a one-shot in
your deploy pipeline.

### The DoM/DoW quirk (Vixie semantic)

When **both** day-of-month and day-of-week are restricted (neither
is `*`), the entry fires when **either** matches. This is Vixie
cron's canonical behavior. Example:

```
30 4 1,15 * 5
```

Fires at 04:30 on the 1st, on the 15th, **and** every Friday. If
either DoM or DoW is `*`, the restricted field alone decides.

## Job fields

| Field       | Required | Default    | Notes                                                        |
| ----------- | -------- | ---------- | ------------------------------------------------------------ |
| `name`      | yes      | —          | Unique within the file. Appears in logs, metrics, OTEL spans. |
| `schedule`  | yes      | —          | cron(5) spec. See above.                                     |
| `command`   | yes      | —          | Argv list. Never a shell string. Argv[0] must be on `$PATH`. |
| `env`       | no       | `{}`       | Merged into `os.Environ`; overrides replace, never append.   |
| `timeout`   | no       | none       | Per-run upper bound. On expiry the process is killed.        |
| `timezone`  | no       | file-level | IANA zone (e.g. `America/New_York`).                         |
| `enabled`   | no       | `true`     | `false` keeps the entry in the file but skips scheduling.    |
| `policy`    | no       | `skip`     | Overlap handling — see below.                                |

## Policies

| Policy  | Behavior                                                                |
| ------- | ----------------------------------------------------------------------- |
| `skip`  | Default. If the previous invocation is still running, drop the fire.   |
| `delay` | Queue the fire; run it when the previous invocation finishes.          |
| `allow` | Start concurrently. Only pick this if the work is truly reentrant.     |

`skip` is the default because scheduled polls are usually
idempotent and running two at once is a latent bug. `delay` is
right for strictly sequential work (e.g. a migration applier).

## Compat

The schedule field is compatible with cron(5) — a line that works
in `/etc/crontab` works in astromech. The surrounding structure is
not. Known differences:

- No shell. `command` is argv; never a `sh -c` string.
- No `@reboot` schedule.
- `MAILTO` / `PATH` lines from the top of a classic crontab are
  modelled as the file-level `env` and per-job `env` instead.
- Overlapping fires have an explicit policy. cron(5) has no
  position on this — Vixie cron just runs them concurrently.
