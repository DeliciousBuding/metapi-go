package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
)

func TestReadyReportsDrainingWhenShutdownStarts(t *testing.T) {
	db := sqlitetest.Open(t)
	t.Cleanup(func() { markReadinessDraining(false) })

	markReadinessDraining(true)
	rec := httptest.NewRecorder()
	Ready(db)(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready while draining: got %d, want %d body=%s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}

	var body HealthStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode ready body: %v", err)
	}
	if body.Status != "draining" || body.Database != "ok" {
		t.Fatalf("ready body while draining = %+v, want status=draining database=ok", body)
	}
}

// TestReadyFailsFastWhenPoolIsExhausted pins the #1701 contract: with every
// application connection taken, /ready answers 503 within its ping budget
// instead of hanging until the client gives up.
func TestReadyFailsFastWhenPoolIsExhausted(t *testing.T) {
	db := sqlitetest.Open(t)
	conn, err := db.Conn(context.Background())
	if err != nil {
		t.Fatalf("take the only connection: %v", err)
	}
	t.Cleanup(func() { conn.Close() })

	rec := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		defer close(done)
		Ready(db)(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))
	}()
	select {
	case <-done:
	case <-time.After(3 * readinessPingTimeout):
		t.Fatalf("/ready did not answer within %s with the pool exhausted", 3*readinessPingTimeout)
	}

	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("ready with the pool exhausted: got %d, want %d body=%s", rec.Code, http.StatusServiceUnavailable, rec.Body.String())
	}
	var body HealthStatus
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode ready body: %v", err)
	}
	if body.Status != "degraded" || body.Database != "error" {
		t.Fatalf("ready body with the pool exhausted = %+v, want status=degraded database=error", body)
	}
}
