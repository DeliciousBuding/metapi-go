package proxyhandler

import (
	"strconv"
	"testing"
	"testing/synctest"
	"time"
)

func TestCodexSessionCacheFullUpdate(t *testing.T) {
	ResetCodexSessionResponseStoreForTest()
	defer ResetCodexSessionResponseStoreForTest()
	for i := range codexSessionMaxKeys {
		setCodexSessionResponseID(strconv.Itoa(i), "initial")
	}
	setCodexSessionResponseID("1", "updated")
	for i := range codexSessionMaxKeys {
		want := "initial"
		if i == 1 {
			want = "updated"
		}
		if got := getCodexSessionResponseID(strconv.Itoa(i)); got != want {
			t.Fatalf("key %d: got %q want %q", i, got, want)
		}
	}
	setCodexSessionResponseID("new", "inserted")
	if getCodexSessionResponseID("0") != "" || getCodexSessionResponseID("new") != "inserted" || getCodexSessionResponseID("1") != "updated" {
		t.Fatal("insertion at capacity did not replace oldest entry")
	}
}

func TestCodexSessionCacheSlidingExpiry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ResetCodexSessionResponseStoreForTest()
		defer ResetCodexSessionResponseStoreForTest()
		setCodexSessionResponseID("idle", "old")
		setCodexSessionResponseID("active", "live")
		ttl := codexSessionTTL()
		time.Sleep(ttl - time.Millisecond)
		if getCodexSessionResponseID("active") != "live" {
			t.Fatal("entry expired early")
		}
		time.Sleep(time.Millisecond)
		if getCodexSessionResponseID("idle") != "" {
			t.Fatal("expired entry returned")
		}
		setCodexSessionResponseID("new", "new")
		if getCodexSessionResponseID("active") != "live" {
			t.Fatal("recently accessed entry expired")
		}
	})
}
