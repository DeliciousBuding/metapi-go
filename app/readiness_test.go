package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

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
