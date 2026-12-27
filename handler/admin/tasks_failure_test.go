package admin

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/go-chi/chi/v5"
)

func TestTaskTerminalMessageSurvivesColdLookup(t *testing.T) {
	for _, postgres := range []bool{false, true} {
		setup := setupTokensTest
		name := "sqlite"
		if postgres {
			setup, name = setupTokensPostgresTest, "postgres"
		}
		t.Run(name, func(t *testing.T) {
			db, _ := setup(t)
			resetBackgroundTasksForTests()
			SetBackgroundTaskDB(db)
			t.Cleanup(func() { resetBackgroundTasksForTests(); SetBackgroundTaskDB(nil) })
			task, _ := StartBackgroundTask(BackgroundTaskStartOptions{Title: "Fixture", Type: "fixture"}, func() (any, error) { return nil, nil })
			waitAllBackgroundTasksForTests(3 * time.Second)
			updateBackgroundTaskDBMessage(task.ID, "late progress")
			got, err := loadBackgroundTaskDB(t.Context(), db, task.ID)
			if err != nil || got == nil || got.Status != BackgroundTaskSucceeded || got.Message != "Fixture completed" || got.FinishedAt == nil {
				t.Fatalf("unexpected durable task: %+v, %v", got, err)
			}
		})
	}
}

func TestTaskLookupDoesNotHideStoreFailure(t *testing.T) {
	resetBackgroundTasksForTests()
	db := sqlitetest.Open(t)
	r := chi.NewRouter()
	RegisterTasksRoutes(r, db)
	t.Cleanup(func() { SetBackgroundTaskDB(nil); resetBackgroundTasksForTests() })
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/tasks", "/api/tasks/missing"} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 500 {
			t.Errorf("%s on unavailable database = %d", path, w.Code)
		}
	}
}

func TestTaskRetainsRunningEntryAndLogOrder(t *testing.T) {
	setupTasksTest(t)
	stop := make(chan struct{})
	defer func() { close(stop); resetBackgroundTasksForTests() }()
	task, _ := StartBackgroundTask(BackgroundTaskStartOptions{Type: "test", DedupeKey: "retention"}, func() (any, error) { <-stop; return nil, nil })
	for i := 0; i < backgroundTaskLogLimit+3; i++ {
		AppendBackgroundTaskLog(task.ID, "progress")
	}
	got := getBackgroundTask(nil, task.ID)
	if len(got.Logs) != backgroundTaskLogLimit || got.Logs[0].Seq != 4 || got.Logs[len(got.Logs)-1].Seq != backgroundTaskLogLimit+3 {
		t.Error("truncated log lost monotonic sequence")
	}
	backgroundTasksMu.Lock()
	cleanupExpiredBackgroundTasksLocked(time.Now().Add(7 * time.Hour))
	backgroundTasksMu.Unlock()
	if getBackgroundTask(nil, task.ID) == nil {
		t.Error("running task lost before completion")
	}
}

func TestTaskPanicRecordsFailureAndReleasesDedupe(t *testing.T) {
	setupTasksTest(t)
	t.Cleanup(resetBackgroundTasksForTests)
	opts := BackgroundTaskStartOptions{Type: "test", DedupeKey: "panic"}
	task, _ := StartBackgroundTask(opts, func() (any, error) { panic("synthetic private detail") })
	waitAllBackgroundTasksForTests(time.Second)
	got := getBackgroundTask(nil, task.ID)
	if got.Status != BackgroundTaskFailed || got.Error == nil || *got.Error != "background task panicked" {
		t.Fatal("expected a redacted terminal failure")
	}
	if _, reused := StartBackgroundTask(opts, func() (any, error) { return nil, nil }); reused {
		t.Error("panic kept dedupe lock")
	}
}
