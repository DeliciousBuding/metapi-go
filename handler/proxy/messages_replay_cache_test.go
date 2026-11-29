package proxyhandler

import (
	"testing"
	"time"
)

func TestMessagesReplayExpiryAfterRefreshAndConflict(t *testing.T) {
	c := newMessagesReplayCache()
	now := time.Unix(0, 0)
	c.now = func() time.Time { return now }
	var a, b messagesReplayKey
	b.group[0] = 1
	for _, key := range []messagesReplayKey{a, b} {
		if err := c.put(key, 1, "record"); err != nil {
			t.Fatal(err)
		}
	}
	now = now.Add(c.ttl / 2)
	if err := c.put(a, 1, "record"); err != nil {
		t.Fatal(err)
	}
	if err := c.put(b, 2, "record"); err == nil {
		t.Fatal("accepted conflicting channel")
	}
	if _, ok := c.get(b); !ok {
		t.Fatal("lost live record")
	}
	now = now.Add(c.ttl / 2)
	if _, ok := c.get(b); ok {
		t.Fatal("conflict or read extended expiry")
	}
	if _, ok := c.get(a); !ok {
		t.Fatal("refresh lost to earlier expiry")
	}
	now = now.Add(c.ttl / 2)
	if _, ok := c.get(a); ok || c.bytes != 0 {
		t.Fatal("retained expired record")
	}
}
