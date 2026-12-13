# Schedules

How to write the `schedule` field. A line that works in
`/etc/crontab` works here.

**On this page:** [Fields](#fields) · [Expression forms](#expression-forms) · [Aliases](#aliases) · [The DoM/DoW quirk](#the-domdow-quirk) · [Differences from cron](#differences-from-cron)

## Fields

Five whitespace-separated fields:

```text
<minute> <hour> <day-of-month> <month> <day-of-week>
```

| Field        | Range       | Named values                |
| ------------ | ----------- | --------------------------- |
| minute       | 0–59        | —                           |
| hour         | 0–23        | —                           |
| day-of-month | 1–31        | —                           |
| month        | 1–12        | `JAN` … `DEC`               |
| day-of-week  | 0–6 (0=Sun) | `SUN` `MON` … `SAT`         |

Named values are case-insensitive. Day-of-week also accepts `7` for
Sunday, matching Vixie cron.

## Expression forms

| Form     | Meaning                                 | Example (minute field)     |
| -------- | --------------------------------------- | -------------------------- |
| `*`      | Every value                             | every minute               |
| `N`      | Exactly N                               | `30` → :30                 |
| `N-M`    | Inclusive range                         | `0-4` → :00–:04            |
| `A,B,C`  | List (terms may be ranges or steps)     | `0,30` → :00 and :30       |
| `*/S`    | Every S from the field minimum          | `*/15` → :00 :15 :30 :45   |
| `N-M/S`  | Every S within the range                | `0-30/10` → :00 :10 :20 :30 |
| `N/S`    | Every S starting at N                   | `0/15` → :00 :15 :30 :45   |

## Aliases

| Alias                   | Equivalent  |
| ----------------------- | ----------- |
| `@yearly` / `@annually` | `0 0 1 1 *` |
| `@monthly`              | `0 0 1 * *` |
| `@weekly`               | `0 0 * * 0` |
| `@daily` / `@midnight`  | `0 0 * * *` |
| `@hourly`               | `0 * * * *` |

`@reboot` is rejected — it's a startup hook, not a time-based
schedule. Use a systemd `After=` unit or a one-shot step in your
deploy pipeline instead.

## The DoM/DoW quirk

When **both** day-of-month and day-of-week are restricted (neither is
`*`), the job fires when **either** matches:

```text
30 4 1,15 * 5
```

This fires at 04:30 on the 1st, on the 15th, **and** every Friday —
not only on Fridays that fall on the 1st or 15th. If either field is
`*`, the other one alone decides. This is Vixie cron's behavior, kept
on purpose.

## Differences from cron

The schedule syntax is cron(5)-compatible; the file around it is not
`/etc/crontab`:

- `command` is an argv list — no shell. See [Configuration](configuration.md#command-is-argv-not-a-shell-string).
- No `@reboot`.
- `PATH=` / `MAILTO=` lines become per-job `env`.
- Overlapping runs follow an explicit [policy](configuration.md#overlap-policies).
  Vixie cron just runs them concurrently.
