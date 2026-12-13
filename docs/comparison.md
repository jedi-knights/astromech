# Comparison

When to pick astromech, and when something else fits better.

| Option              | Pick it when…                                             | astromech adds                                                       |
| ------------------- | --------------------------------------------------------- | -------------------------------------------------------------------- |
| robfig/cron         | You want a mature in-process Go library                   | OTEL hooks, YAML daemon mode, per-job timeout and overlap policy, context-carrying `Job` |
| systemd timers      | You run an OS-local daemon on a host you manage           | Works where systemd isn't part of the runtime (Fly, containers, Kubernetes) |
| GitHub Actions cron | Minute-level drift and per-run runner cost are acceptable | Runs in-process, no per-tick cost, accurate to the second            |

## robfig/cron

A great library and the architectural inspiration: bit-set fields, a
single central timer, and `Chain` middleware all come from it.
astromech keeps those and adds the items above.

## systemd timers

The right tool for daemons that live on a host. astromech is for
processes you deploy as an image, where there is no systemd.

## GitHub Actions cron

Fine for infrequent, drift-tolerant work. Scheduled workflows can
start minutes late and each run pays for a runner.
