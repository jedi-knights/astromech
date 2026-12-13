# Library

Use `pkg/cron` directly from Go — no YAML, no daemon. The YAML loader
and process executor live in `internal/` on purpose; the library is
the public surface.

**On this page:** [Quick start](#quick-start) · [Key types](#key-types) · [Options](#options) · [Wrappers](#wrappers)

## Quick start

```go
sched := cron.New(
    cron.WithLogger(slog.Default()),
    cron.WithChain(cron.NewChain(cron.Recover(slog.Default()))),
)

_, err := sched.Add("tick", "*/5 * * * *", cron.JobFunc(func(ctx context.Context) error {
    // do work; honour ctx.Done()
    return nil
}))
if err != nil {
    return err
}

sched.Start()
defer sched.Stop(context.Background())
```

`Stop` takes a context: it waits for running jobs until the context
is done, then returns an error if they haven't drained.

## Key types

| Type                    | Role                                                                 |
| ----------------------- | -------------------------------------------------------------------- |
| `cron.Schedule`         | `Next(time.Time) time.Time` — the whole seam for a non-cron schedule. |
| `cron.Job` / `JobFunc`  | A unit of work: `Run(ctx) error`. Honour `ctx`.                       |
| `cron.Hook`             | Observability seam: `OnStart` / `OnDone` around every run.            |
| `cron.JobWrapper`       | Middleware around a `Job`; compose with `cron.NewChain`.              |

To run on something other than a cron expression, implement
`Schedule` and register it with `sched.AddSchedule(name, schedule, job)`.

## Options

| Option                | Effect                                           |
| --------------------- | ------------------------------------------------ |
| `cron.WithLogger`     | `*slog.Logger` for scheduler events              |
| `cron.WithChain`      | Wrappers applied to every job                    |
| `cron.WithHook`       | Observability hook (see [Observability](observability.md)) |
| `cron.WithLocation`   | Default timezone for parsed schedules            |
| `cron.WithClock`      | Inject a clock — useful in tests                 |

## Wrappers

| Wrapper                      | Behavior                                         |
| ---------------------------- | ------------------------------------------------ |
| `cron.Recover(log)`          | Turns a panic in a job into a logged error       |
| `cron.SkipIfStillRunning(log)`  | Drops a fire while the previous run is active |
| `cron.DelayIfStillRunning(log)` | Queues a fire until the previous run finishes |

These are what the daemon's `policy: skip | delay` map to.
