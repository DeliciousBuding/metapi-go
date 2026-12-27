package scheduler

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestSiteAnnouncementSyncFuncInvoked(t *testing.T) {
	t.Cleanup(func() { SetDefaultSiteAnnouncementSyncFunc(nil) })

	var called atomic.Int64
	SetDefaultSiteAnnouncementSyncFunc(func(ctx context.Context, db *store.DB) SiteAnnouncementSyncResult {
		called.Add(1)
		return SiteAnnouncementSyncResult{ScannedSites: 2, Inserted: 1}
	})

	s := NewSiteAnnouncementScheduler(nil, &config.Config{})
	if s.syncFunc == nil {
		t.Fatal("expected default SyncFunc to be picked up")
	}
	// Direct locked path without DB/lease: call syncFunc shape
	result := s.syncFunc(t.Context(), nil)
	if result.ScannedSites != 2 || result.Inserted != 1 {
		t.Fatalf("result = %+v", result)
	}
	if called.Load() != 1 {
		t.Fatalf("called=%d", called.Load())
	}
}

func TestSiteAnnouncementResidualWhenNil(t *testing.T) {
	t.Cleanup(func() { SetDefaultSiteAnnouncementSyncFunc(nil) })
	SetDefaultSiteAnnouncementSyncFunc(nil)
	s := NewSiteAnnouncementScheduler(nil, &config.Config{})
	s.SetSyncFunc(nil)
	if s.syncFunc != nil {
		t.Fatal("expected nil SyncFunc")
	}
}
