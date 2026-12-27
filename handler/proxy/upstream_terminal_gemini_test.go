package proxyhandler

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/proxy"
)

func TestNativeGeminiCompletionHTTP(t *testing.T) {
	up := directWireFixtures[3]
	complete := directNativeSSE(up)[0]
	partial := strings.Replace(complete, `,"finishReason":"STOP"`, "", 1)
	tail := `data: {"usageMetadata":{"promptTokenCount":5,"candidatesTokenCount":2,"totalTokenCount":7}}`
	for _, tc := range []struct {
		name, wire    string
		reset, failed bool
	}{
		{"complete", complete, false, false},
		{"missing-finish", partial, false, true},
		{"second-unfinished", complete + "data: {\"candidates\":[{\"index\":1}]}\n\n", false, true},
		{"cut-after-finish", partial + `data: {"candidates":[{"finishReason":"STOP"}]`, false, true},
		{"bad-tail", complete + `data: {"usageMetadata":`, false, true},
		{"only-usage", tail, false, true},
		{"usage-after-finish", "data: {\"candidates\":[{\"finishReason\":\"SAFETY\"}]}\r\n\r\n: heartbeat\r\n\r\n" + tail, false, false},
		{"provider-error", partial + "event: error\ndata: {\"error\":{\"code\":503,\"message\":\"unavailable\"}}\n\n", false, true},
		{"provider-error-after-finish", complete + `data: {"error":{"code":503,"message":"unavailable"}}`, false, true},
		{"reset-after-finish", complete, true, true},
		{"reset-after-usage", tail, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				if tc.reset {
					w.Header().Set("Content-Length", strconv.Itoa(len(tc.wire)+64))
				}
				_, _ = io.WriteString(w, tc.wire)
				w.(http.Flusher).Flush()
			}))
			defer server.Close()
			installAxonHubEndpointFixture(t, up.provider, server.URL, nil)
			logs := make(chan proxy.ProxyLogEntry, 4)
			getUpstreamConfig().LogProxy = func(_ context.Context, entry proxy.ProxyLogEntry) error { logs <- entry; return nil }
			out := callPlatformHTTP(t, up, true, nil)
			if out.Code != http.StatusOK || out.Body.String() != tc.wire || calls.Load() != 1 || len(logs) != 1 {
				t.Fatalf("HTTP %d calls=%d attempts=%d wire=%q", out.Code, calls.Load(), len(logs), out.Body.String())
			}
			status, code := "success", http.StatusOK
			if tc.failed {
				status, code = "failed", http.StatusBadGateway
			}
			if entry := platformUsage(t, logs, status, 5, 2); entry.HTTPStatus != code {
				t.Errorf("logged HTTP=%d, want %d", entry.HTTPStatus, code)
			}
		})
	}
}

func TestNativeGeminiEmptyStream(t *testing.T) {
	req := makeProxyReq("POST", "/v1beta/models/native:streamGenerateContent", `{}`)
	out := httptest.NewRecorder()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: http.NoBody}
	usage, end, _ := handleStreamUpstream(out, req, resp, 1)
	var body struct {
		Error struct {
			Code            int
			Message, Status string
		}
	}
	if usage.Found || end != streamEndedUpstreamFault || out.Code != http.StatusBadGateway || out.Header().Get("Content-Type") != "application/json" ||
		json.Unmarshal(out.Body.Bytes(), &body) != nil || body.Error.Code != out.Code || body.Error.Status != "INTERNAL" || body.Error.Message == "" {
		t.Fatalf("empty stream end=%v usage=%+v HTTP=%d body=%q", end, usage, out.Code, out.Body.String())
	}
}

func TestNativeGeminiTerminalReader(t *testing.T) {
	const path = "/gemini/v1/models/native:streamGenerateContent?alt=sse"
	frame := func(data string) string { return "data: " + data + "\r\n\r\n" }
	stop := frame(`{"candidates":[{"finishReason":"STOP"}]}`)
	block := frame(`{"promptFeedback":{"blockReason":"SAFETY"}}`)
	partial := frame(`{"candidates":[{},{}]}`) + stop
	for _, tc := range []struct {
		name, wire string
		complete   bool
	}{
		{"empty", "", false},
		{"foreign-terminal", ": ping\n\ndata: [DONE]\n\n", false},
		{"no-candidates", frame(`{"candidates":[],"promptFeedback":{"blockReason":" ","safetyRatings":[{"blocked":false}]}}`), false},
		{"unset-block", frame(`{"promptFeedback":{"blockReason":"BLOCK_REASON_UNSPECIFIED"}}`), false},
		{"blocked", block, true},
		{"blocked-rating", frame(`{"promptFeedback":{"safetyRatings":[{"blocked":true}]}}`), true},
		{"blocked-message", frame(`{"candidates":[],"promptFeedback":{"blockReasonMessage":"blocked"}}`), true},
		{"blank-reason", frame(`{"candidates":[{"finishReason":" "}]}`), false},
		{"unset-reason", frame(`{"candidates":[{"finishReason":"FINISH_REASON_UNSPECIFIED"}]}`), false},
		{"no-final-separator", "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"猫\"}]},\r\ndata: \"finishReason\":\"FUTURE_REASON\"}]}", true},
		{"implicit-partial", partial, false},
		{"implicit-complete", partial + frame(`{"candidates":[{"index":1,"finishReason":"MAX_TOKENS"}]}`), true},
		{"explicit-reserved", frame(`{"candidates":[{},{"index":0,"finishReason":"STOP"}]}`), false},
		{"sparse-complete", frame(`{"candidates":[{"index":4},{"index":2,"finishReason":"STOP"}]}`) + frame(`{"candidates":[{"index":4,"finishReason":"SAFETY"}]}`), true},
		{"late-candidate", stop + frame(`{"candidates":[{"index":2}]}`), false},
		{"block-after-candidate", partial + block, false},
		{"block-before-candidate", block + partial, false},
		{"malformed-before-stop", frame(`{"candidates":[`) + stop, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, size := range []int{1, 4096} {
				source := &terminalChunkReader{data: []byte(tc.wire), size: size, end: io.EOF}
				out, err := io.ReadAll(withNativeTerminalBody(source, path))
				if (err == nil) != tc.complete || string(out) != tc.wire {
					t.Fatalf("read size=%d err=%v wire=%q", size, err, out)
				}
			}
		})
	}
	for _, end := range []error{context.Canceled, context.DeadlineExceeded, io.ErrUnexpectedEOF} {
		source := &terminalChunkReader{data: []byte(stop), size: 1, end: end}
		if _, err := io.ReadAll(withNativeTerminalBody(source, path)); !errors.Is(err, end) {
			t.Fatalf("finishReason hid read error %v: %v", end, err)
		}
	}
}

func TestNativeGeminiBlockedStreamWithModelMapping(t *testing.T) {
	previous := config.RuntimeSafe()
	config.UpdateRuntime(func(cfg *config.RuntimeSettings) { cfg.ProxyEmptyContentFailEnabled = true })
	t.Cleanup(func() { config.SetRuntime(previous) })
	wire := `data: {"promptFeedback":{"blockReason":"SAFETY"},"modelVersion":"provider-model","usageMetadata":{"promptTokenCount":5}}`
	req := makeProxyReq("POST", "/v1beta/models/native:streamGenerateContent", `{}`)
	req = req.WithContext(context.WithValue(req.Context(), downstreamResponseModelKey{}, "public-model"))
	out := httptest.NewRecorder()
	resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(wire))}
	usage, end, verdict := handleStreamUpstream(out, req, resp, 1)
	if end != streamEndedNormally || verdict != nil && verdict.Failed || usage.PromptTokens != 5 || usage.UpstreamReportedModel == nil || *usage.UpstreamReportedModel != "provider-model" {
		t.Fatalf("blocked response end=%v verdict=%+v usage=%+v", end, verdict, usage)
	}
	if got := out.Body.String(); !strings.Contains(got, `"modelVersion":"public-model"`) || !strings.Contains(got, `"blockReason":"SAFETY"`) || strings.Contains(got, "candidates") {
		t.Fatalf("mapped blocked response: %s", got)
	}

	// A normal STOP without output is still subject to the configured check.
	resp.Body = io.NopCloser(strings.NewReader("data: {\"candidates\":[{\"finishReason\":\"STOP\"}]}\n\n"))
	_, end, verdict = handleStreamUpstream(httptest.NewRecorder(), req, resp, 1)
	if end != streamEndedNormally || verdict == nil || verdict.Code != proxy.FailureCodeEmptyContent {
		t.Fatalf("ordinary empty response end=%v verdict=%+v", end, verdict)
	}
}
