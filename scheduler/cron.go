package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/schedulespec"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/robfig/cron/v3"
)

// stopDrainBudget bounds how long cronRunner.stop waits for in-flight cron
// jobs and intervalRunner.stop waits for in-flight runs before giving up.
// Mirrors the bounded proxy_log batch-writer drain in cmd/server/main.go:
// graceful shutdown must see a drained scheduler, but a stuck job cannot be
// allowed to block shutdown indefinitely.
const stopDrainBudget = 5 * time.Second

// maxStartupJitter caps the immediate-run startup jitter. Without a cap,
// long intervals (e.g. 60min retention passes) would delay their first run
// by up to interval/10 (6min); 30s spreads the startup burst without
// meaningfully delaying any first pass.
const maxStartupJitter = 30 * time.Second

// defaultStartupJitter returns a uniform random delay in [0, interval/10),
// capped at maxStartupJitter. Registry.StartAll starts every scheduler in
// the same instant; without jitter all immediate first runs hit the DB
// within the same ~2ms window and same-interval passes stay aligned on the
// same millisecond forever. Injecting a per-runner delay both spreads the
// startup burst and de-synchronizes steady-state ticks. math/rand is
// auto-seeded since Go 1.20, so every process gets a fresh spread.
func defaultStartupJitter(interval time.Duration) time.Duration {
	spread := interval / 10
	if spread > maxStartupJitter {
		spread = maxStartupJitter
	}
	if spread <= 0 {
		return 0
	}
	return time.Duration(rand.Int63n(int64(spread)))
}

// RandomCronInWindow picks a random HH:mm inside [start, end] and returns a
// daily cron expression "m h * * *" (5-field). Bounds are "HH:mm" in 24h
// format; start must be <= end. E1: the roll is re-done
// per scheduler start / schedule update, giving load spreading + anti-
// fingerprint behavior for daily tasks like check-in without a re-roll job.
func RandomCronInWindow(start, end string) (string, error) {
	startMin, endMin, err := schedulespec.WindowBounds(start, end)
	if err != nil {
		return "", err
	}
	span := endMin - startMin + 1 // inclusive
	roll := startMin + rand.Intn(span)
	return fmt.Sprintf("%d %d * * *", roll%60, roll/60), nil
}

func ValidateCronExpr(expr string) bool {
	return config.ValidateCronExpr(expr)
}

func ParseCronExpr(expr string) error {
	_, err := config.ParseSchedule(expr)
	return err
}

// Recover at the job boundary so one panic cannot stop other schedules.
func safeJob(name string, fn func()) {
	defer func() {
		if rec := recover(); rec != nil {
			slog.Error("scheduler job panicked", "name", name, "panic", rec)
		}
	}()
	fn()
}

// cronRunner wraps a robfig/cron scheduler with panic-safe job execution.
type cronRunner struct {
	cron   *cron.Cron
	cancel context.CancelFunc
}

func newCronRunner() *cronRunner {
	return &cronRunner{
		cron: cron.New(),
	}
}

func (cr *cronRunner) addJob(spec string, fn func()) (cron.EntryID, error) {
	schedule, err := config.ParseSchedule(spec)
	if err != nil {
		return 0, err
	}
	return cr.cron.Schedule(schedule, cron.FuncJob(func() { safeJob(spec, fn) })), nil
}

// startContextCron binds a job to both the application and this cron
// generation: replacing the schedule cancels and drains in-flight work.
func startContextCron(parent context.Context, spec string, fn func(context.Context)) (*cronRunner, error) {
	cr := newCronRunner()
	ctx, cancel := context.WithCancel(parent)
	if _, err := cr.addJob(spec, func() { fn(ctx) }); err != nil {
		cancel()
		return nil, err
	}
	cr.cancel = cancel
	cr.start()
	return cr, nil
}

// start begins executing scheduled jobs.
func (cr *cronRunner) start() {
	cr.cron.Start()
}

// stop halts scheduling and waits (boundedly) for in-flight jobs to finish.
// robfig's Cron.Stop returns a context that closes once every running job
// has returned; waiting on it instead of discarding it is what makes a
// graceful shutdown actually observe a drained scheduler. Waits are capped
// by stopDrainBudget so a stuck job cannot block shutdown forever.
func (cr *cronRunner) stop() {
	if cr.cancel != nil {
		cr.cancel()
	}
	drained := cr.cron.Stop()
	select {
	case <-drained.Done():
	case <-time.After(stopDrainBudget):
		slog.Warn("cron stop: in-flight jobs did not drain within budget", "budget", stopDrainBudget)
	}
}

// Each generation owns its ticker and drain signal. Only its loop starts
// workers, and the loop waits for them after it stops dispatching ticks.
type intervalGeneration struct {
	stop chan struct{}
	done chan struct{}
}

type intervalRunner struct {
	mu      sync.Mutex
	current *intervalGeneration
	jitter  func(time.Duration) time.Duration
}

func (r *intervalRunner) startupJitter(interval time.Duration) time.Duration {
	if r.jitter != nil {
		return r.jitter(interval)
	}
	return defaultStartupJitter(interval)
}

func (r *intervalRunner) start(ctx context.Context, interval time.Duration, immediate bool, run func()) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.current != nil {
		return nil
	}
	g := &intervalGeneration{stop: make(chan struct{}), done: make(chan struct{})}
	r.current = g
	ticker := time.NewTicker(interval)
	var first *time.Timer
	var firstTick <-chan time.Time
	if immediate {
		first = time.NewTimer(r.startupJitter(interval))
		firstTick = first.C
	}
	go func() {
		var workers sync.WaitGroup
		defer close(g.done)
		defer workers.Wait()
		defer ticker.Stop()
		if first != nil {
			defer first.Stop()
		}
		for {
			select {
			case <-ctx.Done():
				return
			case <-g.stop:
				return
			case <-firstTick:
				firstTick = nil
			case <-ticker.C:
			}
			// Serialize dispatch with detach when a tick and stop become ready together.
			r.mu.Lock()
			if r.current != g || ctx.Err() != nil {
				r.mu.Unlock()
				return
			}
			workers.Go(func() { safeJob("interval-runner", run) })
			r.mu.Unlock()
		}
	}()
	return nil
}

// detach stops dispatch under the caller's lifecycle lock. Drain after
// releasing any lock the in-flight job needs to finish.
func (r *intervalRunner) detach() *intervalGeneration {
	r.mu.Lock()
	defer r.mu.Unlock()
	g := r.current
	if g != nil {
		close(g.stop)
		r.current = nil
	}
	return g
}

func (g *intervalGeneration) drain() error {
	if g == nil {
		return nil
	}
	select {
	case <-g.done:
	case <-time.After(stopDrainBudget):
		slog.Warn("interval runner stop: in-flight runs did not finish within budget", "budget", stopDrainBudget)
	}
	return nil
}

func (r *intervalRunner) stop() error { return r.detach().drain() }
