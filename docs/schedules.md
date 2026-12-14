# Schedules

How to write the `schedule` field. A line that works in
`/etc/crontab` works here.

**On this page:** [Fields](#fields) · [Expression forms](#expression-forms) · [Aliases](#aliases) · [The DoM/DoW quirk](#the-domdow-quirk) · [Daylight saving time](#daylight-saving-time) · [Differences from cron](#differences-from-cron)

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
| `@reboot`               | once, when astromech starts |

`@reboot` runs the job once each time the daemon starts. In a container
that means each container start. A config reload does not run it again,
and its overlap policy still applies. Library users get the same
behavior from `cron.AtStartup()`.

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

## Daylight saving time

Schedules are evaluated in the job's `timezone`. When that zone changes
its clocks, astromech follows Vixie cron. Which rule applies depends on
the schedule:

- **Interval jobs** have a minute or hour field that starts with `*`,
  such as `*/15 * * * *` or `0 * * * *`. They follow real elapsed time.
- **Fixed-time jobs** are everything else, such as `30 2 * * *` or
  `@daily`. They run once per scheduled wall-clock time.

| Clock change | Interval job | Fixed-time job |
|---|---|---|
| Spring forward: 02:00 jumps to 03:00 | Times in the skipped hour don't happen; `*/15` goes 01:45 → 03:00 | A time in the skipped hour runs **once, at 03:00**; several such times still run once |
| Fall back: 01:00–02:00 happens twice | Runs in both passes; hourly runs at 01:00 EDT and 01:00 EST | Runs **once**, the first time 01:30 occurs |

The examples use `America/New_York`. The same rules apply to any zone and
any size of shift, for example the 30-minute change in
`Australia/Lord_Howe`. Zones without DST, such as `UTC` or `Asia/Kolkata`,
are unaffected.

## Differences from cron

The schedule syntax is cron(5)-compatible; the file around it is not
`/etc/crontab`:

- `command` is an argv list — no shell. See [Configuration](configuration.md#command-is-argv-not-a-shell-string).
- `@reboot` means "when astromech starts", not when the machine boots.
- `PATH=` / `MAILTO=` lines become per-job `env`.
- Overlapping runs follow an explicit [policy](configuration.md#overlap-policies).
  Vixie cron just runs them concurrently.
