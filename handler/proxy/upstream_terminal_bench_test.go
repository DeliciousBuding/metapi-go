package proxyhandler

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Measure the real relay with native, text-only Chat Completions responses.
// The two-choice stream guards against attributing host noise to the
// single-choice optimization. Neither case includes upstream network latency.
func BenchmarkNativeChatTextRelay(b *testing.B) {
	const eventCount = 500
	const single = `data: {"id":"fixture-chat","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"ordinary text"},"finish_reason":null}]}` + "\n\n"
	const double = `data: {"id":"fixture-chat","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"ordinary text"},"finish_reason":null},{"index":1,"delta":{"content":"second choice"},"finish_reason":null}]}` + "\n\n"
	const oneStop = `data: {"id":"fixture-chat","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const twoStop = `data: {"id":"fixture-chat","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"},{"index":1,"delta":{},"finish_reason":"stop"}]}` + "\n\n"
	const usage = `data: {"id":"fixture-chat","object":"chat.completion.chunk","choices":[],"usage":{"prompt_tokens":10,"completion_tokens":500,"total_tokens":510}}` + "\n\ndata: [DONE]\n\n"
	for _, tc := range []struct {
		name, event, stop string
	}{
		{"single-choice", single, oneStop},
		{"two-choices", double, twoStop},
	} {
		b.Run(tc.name, func(b *testing.B) {
			wire := strings.Repeat(tc.event, eventCount) + tc.stop + usage
			relay := func() (*httptest.ResponseRecorder, ParsedUsage, streamOutcome) {
				req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				rec := httptest.NewRecorder()
				resp := &http.Response{
					StatusCode: http.StatusOK,
					Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
					Body:       io.NopCloser(strings.NewReader(wire)),
				}
				u, end, _ := handleStreamUpstream(rec, req, resp, 0)
				return rec, u, end
			}
			rec, u, end := relay()
			if rec.Body.String() != wire || u.TotalTokens != 510 || end != streamEndedNormally {
				b.Fatalf("unexpected relay: status=%d usage=%+v end=%v", rec.Code, u, end)
			}
			b.SetBytes(int64(len(wire)))
			b.ReportAllocs()
			for b.Loop() {
				relay()
			}
		})
	}
}
