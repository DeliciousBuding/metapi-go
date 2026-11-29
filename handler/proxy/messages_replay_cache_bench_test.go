package proxyhandler

import (
	"encoding/binary"
	"testing"
)

func BenchmarkMessagesReplayCacheFull(b *testing.B) {
	cache := newMessagesReplayCache()
	keys := make([]messagesReplayKey, cache.maxEntries)
	for i := range keys {
		binary.LittleEndian.PutUint64(keys[i].group[:], uint64(i))
		if err := cache.put(keys[i], 1, "reasoning"); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("Hit", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if _, ok := cache.get(keys[i%len(keys)]); !ok {
				b.Fatal("missing record")
			}
		}
	})
	b.Run("Refresh", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			if err := cache.put(keys[i%len(keys)], 1, "reasoning"); err != nil {
				b.Fatal(err)
			}
		}
	})
}
