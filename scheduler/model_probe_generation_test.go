package scheduler

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
)

type barrierProbe struct {
	entered chan ProbeTarget
	release chan struct{}
}

func (p barrierProbe) ProbeChannel(_ context.Context, target ProbeTarget) (ProbeOutcome, error) {
	p.entered <- target
	<-p.release
	return ProbeOutcome{Status: "success"}, nil
}

func TestModelProbeHotDisableDrainsGeneration(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := openSettingsTestDB(t)
		seedRouteChannel(t, db, "toggle", "test-model", true)
		config.SetRuntime(&config.RuntimeSettings{})
		defer config.SetRuntime(nil)
		s := NewModelProbeScheduler(db, &config.Config{})
		p := barrierProbe{make(chan ProbeTarget, 2), make(chan struct{}, 2)}
		s.SetProbeExecutor(p)
		s.SetHealthRecorder(&fakeRecorder{})
		if err := s.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		old := s.runner.current
		target := <-p.entered // fake time advances exactly one ticker interval
		stopped := make(chan error, 1)
		go func() { stopped <- s.SetEnabled(false) }()
		<-old.stop
		start := time.Now()
		if err := s.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		if err := s.SetEnabled(true); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		select {
		case <-stopped:
			t.Fatal("disable returned while old probe was blocked")
		default:
		}
		p.release <- struct{}{}
		if err := <-stopped; err != nil {
			t.Fatal(err)
		}
		select {
		case <-old.done:
		default:
			t.Fatal("old generation did not exit before drain returned")
		}
		if time.Since(start) != 0 || s.LastRunSummary().Success != 1 || !s.TryAcquireAccountLease(target.AccountID) {
			t.Fatal("old pass failed to publish and release its lease promptly")
		}
		s.ReleaseAccountLease(target.AccountID)
		time.Sleep(time.Minute) // advance the virtual clock to the next generation's first tick
		synctest.Wait()
		if len(p.entered) != 1 {
			t.Fatalf("new generation ran %d probes, want 1", len(p.entered))
		}
		p.release <- struct{}{}
		if err := s.Stop(); err != nil {
			t.Fatal(err)
		}
		if runs := s.RecentRunSummaries(); len(runs) != 2 || runs[0].Success != 1 {
			t.Fatalf("completed passes: %+v", runs)
		}
	})
}
