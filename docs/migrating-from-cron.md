# Migrating from cron

Turn an existing crontab into an astromech config with one command, then
review the result before you use it.

**On this page:** [Convert](#convert) · [What changes](#what-changes) · [What can't convert](#what-cant-convert) · [After converting](#after-converting)

## Convert

```bash
# A user crontab
crontab -l > my.crontab
astromech convert -service my-app my.crontab > astromech.yaml

# /etc/crontab or a file in /etc/cron.d (these have a user field)
astromech convert -system -service host-cron /etc/crontab > astromech.yaml
```

`convert` prints YAML to stdout and nothing on error, so the redirect never
leaves a half-written file. The output starts with a comment listing
anything that didn't carry over exactly.

## What changes

| In the crontab | In astromech |
|---|---|
| `30 2 * * * pg_dump mydb \| gzip > /b/db.gz` | `command: [/bin/sh, -c, pg_dump mydb \| gzip > /b/db.gz]` |
| `@daily`, `@hourly`, `@reboot`, … | the same keyword |
| `NAME=value` lines | `env` on every job after the line, as in cron |
| `SHELL=/bin/bash` | that shell in `command` for later jobs |
| `CRON_TZ=America/New_York` | `timezone` on later jobs |
| `\%` | a literal `%` |
| job names | the program each line runs (`cd / && run-parts …` → `run-parts`), with `-2`, `-3` for repeats |

Cron runs every line through a shell, so the converted commands do too.
The `["/bin/sh", "-c", …]` form makes that explicit. For a command that
doesn't need a shell, you can rewrite it as a plain argument list.

## What can't convert

| Crontab feature | What happens |
|---|---|
| `MAILTO`, `MAILFROM` | Dropped with a note. Each job's output is logged instead (`"msg":"job output"`). |
| The user field in `-system` files | Dropped with a note per line. astromech runs every job as the user astromech runs as. |
| An unescaped `%` | **Error** with the line number. Cron turns `%` into a newline and passes the rest as stdin, which a command list can't express. Escape it as `\%`, or move the input into the command. |
| An invalid schedule or a missing command | **Error** with the line number. |

## After converting

1. Read the notes at the top of the file.
2. Rename jobs if you like; names appear in logs and metrics.
3. Add what crontab can't express: a per-job `timeout`, an overlap
   `policy`, `http_addr` for `/healthz` and `/metrics`. See
   [Configuration](configuration.md).
4. Start it: `astromech -config astromech.yaml`.
