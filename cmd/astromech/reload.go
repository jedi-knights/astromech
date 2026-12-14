package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
	"sort"

	"time"

	"github.com/jedi-knights/astromech/internal/config"
	"github.com/jedi-knights/astromech/internal/executor"
	"github.com/jedi-knights/astromech/pkg/cron"
)

// configPollInterval is how often the daemon checks its config for edits,
// matching cron's once-a-minute check of crontab files. A variable so tests
// can shorten it.
var configPollInterval = time.Minute

// registeredJob is a job the scheduler is running and the config it was
// built from, with its timezone resolved so a file-level timezone change
// counts as a change to the job.
type registeredJob struct {
	id  cron.EntryID
	cfg config.JobConfig
}

// jobSet keeps the scheduler's entries in step with the config, so a reload
// can add, remove, and replace jobs without touching the ones that didn't
// change (whose overlap-policy state then carries over).
type jobSet struct {
	sched *cron.Scheduler
	log   *slog.Logger
	jobs  map[string]registeredJob
}

func newJobSet(sched *cron.Scheduler, log *slog.Logger) *jobSet {
	return &jobSet{sched: sched, log: log, jobs: map[string]registeredJob{}}
}

// reloadSummary reports what apply changed. Name lists are sorted.
type reloadSummary struct {
	added, removed, changed []string
	// bootLater lists @reboot jobs a reload added; like cron, astromech runs
	// @reboot only when it starts, so these first run at the next start.
	bootLater []string
	unchanged int
}

// pendingJob is a job apply has built but not yet registered.
type pendingJob struct {
	name  string
	cfg   config.JobConfig
	sched cron.Schedule
	job   cron.Job
}

// apply makes the scheduler run exactly cfg's enabled jobs. The first call
// (initial) registers everything, @reboot jobs included. Later calls are
// reloads: they never re-run or re-register @reboot jobs. Every new job is
// built before anything is removed, so an error leaves the scheduler as it
// was.
func (js *jobSet) apply(cfg *config.Config, initial bool) (reloadSummary, error) {
	var sum reloadSummary
	desired := map[string]config.JobConfig{}
	for _, j := range cfg.Jobs {
		if !j.IsEnabled() {
			if initial {
				js.log.Info("astromech: skipping disabled job", "name", j.Name)
			}
			continue
		}
		j.Timezone = cfg.LocationFor(j).String()
		desired[j.Name] = j
	}
	if len(desired) == 0 {
		return sum, errors.New("no enabled jobs")
	}

	var pending []pendingJob
	for name, j := range desired {
		cur, exists := js.jobs[name]
		isReboot := config.IsReboot(j.Schedule)
		switch {
		case exists && reflect.DeepEqual(cur.cfg, j):
			sum.unchanged++
			continue
		case !initial && isReboot && exists && config.IsReboot(cur.cfg.Schedule):
			// An edited @reboot job has already had its one run.
			sum.unchanged++
			continue
		case !initial && isReboot:
			if !exists {
				sum.bootLater = append(sum.bootLater, name)
			}
			continue
		}
		sch, err := jobSchedule(cfg, j)
		if err != nil {
			return reloadSummary{}, fmt.Errorf("job %q: %w", name, err)
		}
		pending = append(pending, pendingJob{name: name, cfg: j, sched: sch, job: js.build(j)})
		if exists {
			sum.changed = append(sum.changed, name)
		} else if !initial {
			sum.added = append(sum.added, name)
		}
	}

	// O(n) — set lookup; do not revert to scanning pending for each job.
	replacing := make(map[string]bool, len(pending))
	for _, p := range pending {
		replacing[p.name] = true
	}
	for name, cur := range js.jobs {
		_, keep := desired[name]
		if keep && !replacing[name] {
			continue
		}
		js.sched.Remove(cur.id)
		delete(js.jobs, name)
		if !keep {
			sum.removed = append(sum.removed, name)
		}
	}
	for _, p := range pending {
		id, err := js.sched.AddSchedule(p.name, p.sched, p.job)
		if err != nil {
			return reloadSummary{}, fmt.Errorf("job %q: %w", p.name, err)
		}
		js.jobs[p.name] = registeredJob{id: id, cfg: p.cfg}
	}

	for _, list := range [][]string{sum.added, sum.removed, sum.changed, sum.bootLater} {
		sort.Strings(list)
	}
	return sum, nil
}

// build wraps a job's command in its overlap policy.
func (js *jobSet) build(j config.JobConfig) cron.Job {
	base := cron.Job(executorJob{
		Name:  j.Name,
		Shell: executor.Shell{Name: j.Name, Argv: j.Command, Env: j.Env, Timeout: j.Timeout},
		Log:   js.log,
	})
	return policyWrap(j.Policy, base, js.log)
}

// configFingerprint hashes the names and contents of every file the config
// at path is loaded from. Comparing contents rather than modification times
// catches edits made within the file system's timestamp resolution.
func configFingerprint(path string) (string, error) {
	files, err := config.SourceFiles(path)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			return "", fmt.Errorf("config: %w", err)
		}
		_, _ = fmt.Fprintf(h, "%s\x00", f) // Writes to a hash never fail.
		_, err = io.Copy(h, fh)
		closeErr := fh.Close()
		if err != nil {
			return "", fmt.Errorf("config: read %s: %w", f, err)
		}
		if closeErr != nil {
			return "", fmt.Errorf("config: close %s: %w", f, closeErr)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// watchConfig calls reload on SIGHUP, and whenever the config's contents
// change, checked every configPollInterval. Non-terminating until ctx is
// done; reload runs on this goroutine, so reloads never overlap.
func watchConfig(ctx context.Context, path string, hup <-chan os.Signal, reload func(reason string), log *slog.Logger) {
	last, err := configFingerprint(path)
	if err != nil {
		log.Warn("astromech: cannot read config to watch it", "err", err)
	}
	lastErr := ""
	ticker := time.NewTicker(configPollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-hup:
			reload("SIGHUP")
			if fp, err := configFingerprint(path); err == nil {
				last = fp
			}
		case <-ticker.C:
			fp, err := configFingerprint(path)
			if err != nil {
				// An editor mid-save can leave the file briefly missing; report
				// each distinct problem once instead of every minute.
				if err.Error() != lastErr {
					log.Warn("astromech: cannot read config to check for changes", "err", err)
					lastErr = err.Error()
				}
				continue
			}
			lastErr = ""
			if fp != last {
				last = fp
				reload("config changed")
			}
		}
	}
}

// restartOnlyChanges lists settings that differ between two configs but
// can't take effect without a restart: the service name feeds the OTEL
// resource, and the listener is bound once.
func restartOnlyChanges(prev, next *config.Config, httpAddrFlag string) []string {
	var changed []string
	if prev.Service != next.Service {
		changed = append(changed, "service")
	}
	if prev.ListenAddr(httpAddrFlag) != next.ListenAddr(httpAddrFlag) {
		changed = append(changed, "http_addr")
	}
	return changed
}
