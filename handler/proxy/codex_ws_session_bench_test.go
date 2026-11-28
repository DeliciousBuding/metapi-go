package proxyhandler

import (
	"fmt"
	"strconv"
	"testing"
)

// Parallel steady-state traffic: three sliding-TTL lookups per response update.
func BenchmarkCodexSessionResponseCache(b *testing.B) {
	for _, size := range []int{100, 1000, 10000} {
		b.Run(fmt.Sprint(size), func(b *testing.B) {
			ResetCodexSessionResponseStoreForTest()
			b.Cleanup(ResetCodexSessionResponseStoreForTest)
			keys := make([]string, size)
			for i := range keys {
				keys[i] = strconv.Itoa(i)
				setCodexSessionResponseID(keys[i], "response")
			}
			b.ReportAllocs()
			b.ResetTimer()
			b.RunParallel(func(pb *testing.PB) {
				for i := 0; pb.Next(); i++ {
					key := keys[i%size]
					if i%4 == 0 {
						setCodexSessionResponseID(key, "response")
					} else {
						getCodexSessionResponseID(key)
					}
				}
			})
		})
	}
}
