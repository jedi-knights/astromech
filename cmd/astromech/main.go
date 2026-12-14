// astromech is a Linux-cron-compatible job scheduler driven by YAML.
//
// Flags:
//
//	-config PATH   crontab YAML file, or a directory of them (required)
//	-http-addr     optional listen address for /healthz and /metrics;
//	               overrides the config's http_addr (default "" — use
//	               http_addr, or disabled if that is unset too)
//	-version       print the version and exit
//
// Subcommands:
//
//	convert [-system] [-service NAME] CRONTAB
//	               print a classic crontab as astromech YAML
//
// Shutdown waits up to the config's stop_wait (default 30s) for
// in-flight jobs to finish. SIGINT and SIGTERM both trigger graceful
// shutdown; a second signal forces exit via os.Exit.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jedi-knights/astromech/internal/config"
	"github.com/jedi-knights/astromech/internal/executor"
	"github.com/jedi-knights/astromech/internal/observability"
	"github.com/jedi-knights/astromech/pkg/cron"
	"github.com/jedi-knights/go-platform/httpserver"
	gpotel "github.com/jedi-knights/go-platform/otel"
	"go.opentelemetry.io/otel"
)

const (
	defaultStopWait   = 30 * time.Second
	defaultReadyAfter = 100 * time.Millisecond
)

// version is the release version, stamped at build time by GoReleaser
// via -ldflags "-X main.version=...". Unstamped builds fall back to the
// module version Go records; see resolveVersion.
var version = "dev"

// resolveVersion picks the version -version prints. A GoReleaser stamp
// wins; otherwise a `go install …@vX.Y.Z` build reports the module version
// Go recorded in the binary ("v0.2.2" → "0.2.2", matching the stamp's
// format); otherwise "dev".
func resolveVersion(stamped string, info *debug.BuildInfo, ok bool) string {
	if stamped != "dev" {
		return stamped
	}
	if !ok || info == nil {
		return stamped
	}
	switch v := info.Main.Version; v {
	case "", "(devel)":
		return stamped
	default:
		return strings.TrimPrefix(v, "v")
	}
}

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "astromech: %v\n", err)
		os.Exit(1)
	}
}

// run parses args and runs the daemon until SIGINT/SIGTERM. Logs and
// -version output go to stdout. Taking args and stdout as parameters
// (rather than flag.CommandLine and os.Stdout) keeps it testable.
func run(args []string, stdout io.Writer) error {
	if len(args) > 0 && args[0] == "convert" {
		return runConvert(args[1:], stdout)
	}
	fs := flag.NewFlagSet("astromech", flag.ContinueOnError)
	cfgPath := fs.String("config", "", "crontab YAML file, or a directory of *.yaml/*.yml files (required)")
	httpAddr := fs.String("http-addr", "", "listen address for /healthz and /metrics (e.g. :9464); overrides http_addr")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil // -h / -help: usage already printed to stderr.
		}
		return err
	}

	if *showVersion {
		info, ok := debug.ReadBuildInfo()
		_, err := fmt.Fprintln(stdout, resolveVersion(version, info, ok))
		return err
	}

	if *cfgPath == "" {
		return errors.New("-config is required")
	}

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	log := slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// SIGHUP reloads the config. Registered before the listener starts, so
	// once /healthz answers, a SIGHUP is always caught.
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	defer signal.Stop(hup)

	obs, err := gpotel.New(ctx, gpotel.Config{ServiceName: cfg.Service, SamplerRatio: traceSamplerRatio()})
	if err != nil {
		return fmt.Errorf("init observability: %w", err)
	}
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = obs.Shutdown(shutdownCtx)
	}()

	hook, err := observability.New(otel.GetTracerProvider(), otel.GetMeterProvider())
	if err != nil {
		return fmt.Errorf("init cron hook: %w", err)
	}

	sched := cron.New(
		cron.WithLogger(log),
		cron.WithHook(hook),
		cron.WithChain(cron.NewChain(cron.Recover(log))),
	)

	jobs := newJobSet(sched, log)
	if _, err := jobs.apply(cfg, true); err != nil {
		return fmt.Errorf("register jobs: %w", err)
	}

	sched.Start()
	log.Info("astromech started", "jobs", len(sched.Entries()), "service", cfg.Service)

	if addr := cfg.ListenAddr(*httpAddr); addr != "" {
		go serveOps(ctx, addr, obs.PromHandler, log)
	}

	// current is the config in effect; reloads swap it, shutdown reads it.
	var current atomic.Pointer[config.Config]
	current.Store(cfg)
	reload := func(reason string) {
		next, err := config.Load(*cfgPath)
		if err == nil {
			var sum reloadSummary
			sum, err = jobs.apply(next, false)
			if err == nil {
				prev := current.Swap(next)
				for _, setting := range restartOnlyChanges(prev, next, *httpAddr) {
					log.Warn("astromech: config change needs a restart to take effect", "setting", setting)
				}
				log.Info("astromech: config reloaded", "reason", reason,
					"added", sum.added, "removed", sum.removed, "changed", sum.changed,
					"unchanged", sum.unchanged, "reboot_next_start", sum.bootLater)
				return
			}
		}
		log.Error("astromech: config reload failed; keeping the current config", "reason", reason, "err", err)
	}
	watcherDone := make(chan struct{})
	go func() {
		defer close(watcherDone)
		watchConfig(ctx, *cfgPath, hup, reload, log)
	}()

	<-ctx.Done()
	<-watcherDone // A reload in progress finishes before the scheduler stops.

	stopWait := current.Load().StopWait
	if stopWait == 0 {
		stopWait = defaultStopWait
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), stopWait)
	defer cancel()
	if err := sched.Stop(shutdownCtx); err != nil {
		log.Warn("scheduler shutdown did not drain cleanly", "err", err)
	}
	log.Info("astromech stopped")
	return nil
}

// traceSamplerRatio honors the standard OTEL_TRACES_EXPORTER=none, which
// go-platform's exporter selection ignores: without a collector it prints
// every job's span to stdout. A negative ratio is go-platform's
// never-sample setting (0 means sample everything, despite its doc
// comment), so no span is exported. Metrics are unaffected.
func traceSamplerRatio() float64 {
	if strings.EqualFold(os.Getenv("OTEL_TRACES_EXPORTER"), "none") {
		return -1
	}
	return 0
}

// jobSchedule turns a job's schedule string into a cron.Schedule: @reboot
// runs once at daemon start; anything else is a cron spec evaluated in the
// job's timezone.
func jobSchedule(cfg *config.Config, j config.JobConfig) (cron.Schedule, error) {
	if config.IsReboot(j.Schedule) {
		return cron.AtStartup(), nil
	}
	spec, err := cron.Parse(j.Schedule)
	if err != nil {
		return nil, err
	}
	spec.Location = cfg.LocationFor(j)
	return spec, nil
}

// policyWrap maps the YAML `policy` field to the matching cron
// JobWrapper. The default (empty / "skip") protects the common case —
// idempotent scheduled pollers where overlapping fires are a latent
// bug.
func policyWrap(policy string, j cron.Job, log *slog.Logger) cron.Job {
	switch policy {
	case "", "skip":
		return cron.SkipIfStillRunning(log)(j)
	case "delay":
		return cron.DelayIfStillRunning(log)(j)
	case "allow":
		return j
	default:
		return cron.SkipIfStillRunning(log)(j)
	}
}

// executorJob adapts an executor.Shell into cron.Job, keeping
// pkg/cron free of the executor import.
type executorJob struct {
	Name  string
	Shell executor.Shell
	Log   *slog.Logger
}

// Run executes the job and logs what it printed, as cron mails it: one
// "job output" record when the run wrote to stdout or stderr, at ERROR
// level if the run failed so the output sits next to the failure. Each
// stream is capped by the executor and marked when truncated.
func (e executorJob) Run(ctx context.Context) error {
	res, err := e.Shell.Exec(ctx)
	if e.Log != nil && (res.Stdout != "" || res.Stderr != "") {
		attrs := []any{"name", e.Name, "exit_code", res.ExitCode}
		if res.Stdout != "" {
			attrs = append(attrs, "stdout", res.Stdout)
		}
		if res.Stderr != "" {
			attrs = append(attrs, "stderr", res.Stderr)
		}
		level := slog.LevelInfo
		if err != nil {
			level = slog.LevelError
		}
		e.Log.Log(ctx, level, "job output", attrs...)
	}
	return err
}

func serveOps(ctx context.Context, addr string, promHandler http.Handler, log *slog.Logger) {
	mux := http.NewServeMux()
	mux.Handle("GET /healthz", httpserver.HealthHandler())
	mux.Handle("GET /metrics", promHandler)

	srv := httpserver.New(addr, mux)
	log.Info("astromech ops server starting", "addr", addr)
	if err := srv.Run(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Error("ops server exited with error", "err", err)
	}
}
