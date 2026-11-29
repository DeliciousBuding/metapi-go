package proxyhandler

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSseErrorEventMatchesDecodedObject(t *testing.T) {
	for _, data := range []string{
		`{"choices":[{"delta":{"error":1,"type":"error"}}]}`, `{"text":"\"error\":1"}`,
		`{"error":null}`, `{"error":false}`, `{"error":0}`, `{"error":[]}`, `{"error":""}`,
		`{"type":"response.failed"}`, `{"type":"error"}`, `{"type":"Error"}`,
		`{"\u0065rror":true}`, `{"t\u0079pe":"r\u0065sponse.failed"}`,
		`{"error":true,"error":null}`, `{"type":"error","type":false}`,
		`{"error":true} trailing`, `{"error":1e999}`, `{"other":1e999,"error":true}`,
		`{"Error":true}`, `[ {"error":1} ]`, ``,
	} {
		var obj map[string]any
		valid := json.Unmarshal([]byte(data), &obj) == nil
		for _, event := range []string{"message", "response.failed", "error"} {
			kind, _ := obj["type"].(string)
			want := event != "message" || valid && (obj["error"] != nil || kind == "error" || kind == "response.failed")
			if got := IsSseErrorEvent(SseEvent{Data: data, Event: event}); got != want {
				t.Errorf("event %q, data %q: got %v, want %v", event, data, got, want)
			}
		}
	}
}

func TestParseAndAnalyzeSseStreamMixedLines(t *testing.T) {
	got := ParseAndAnalyzeSseStream("data: {\"nested\":{\"error\":1}}\r\n\n" +
		"id: 12\nevent: custom\r\ndata: {\"error\":\r\ndata: false}\n\r\n" +
		"data: [DONE]\r\n\r\ndata: partial")
	want := []SseEvent{
		{Data: `{"nested":{"error":1}}`, Event: "message"},
		{Data: "{\"error\":\nfalse}", ID: "12", Event: "custom"},
		{Data: "[DONE]", Event: "message"},
	}
	if !reflect.DeepEqual(got.Events, want) || !got.HasDataEvent || !got.HasErrorEvent || !got.HasDoneMarker {
		t.Fatalf("parsed result %+v", got)
	}
}

func TestIncrementalSseAnalyzerMatchesParsedEvents(t *testing.T) {
	raw := ": ping\r\nid: 7\nevent: custom\r\nretry: 42\ndata: first\r\ndata:\ndata:  third\n\r\n" +
		"data: {\"choices\":[],\"model\":\"m\",\"usage\":null}\r\n\n" +
		"data: {\"choices\":[],\"model\":\"m\",\"usage\":{\"total_tokens\":42}}\n\n" +
		"event: response.failed\r\n\r\ndata: [DONE]\n\ndata: partial"
	want, rest := ParseSseStream(raw)
	for size := 1; size <= len(raw); size++ {
		a := newIncrementalSseAnalyzer()
		var events []SseEvent
		a.onEvent = func(ev SseEvent) { events = append(events, ev) }
		for _, chunk := range splitBenchmarkChunks(raw, size) {
			a.Push(chunk)
			clear(chunk) // A callback may retain its event after the network buffer is reused.
		}
		got := a.Result()
		if !reflect.DeepEqual(events, want) || got.PendingBytes != len(rest) || !got.HasDoneMarker || len(got.ErrorEvents) != 1 || got.Usage.TotalTokens != 42 {
			t.Fatalf("size %d: events %#v, result %+v", size, events, got)
		}
	}
}

func TestIncrementalSseAnalyzerRecoversAtSplitOversizedTerminator(t *testing.T) {
	for _, sep := range []string{"\n\n", "\r\n\r\n", "\n\r\n", "\r\n\n"} {
		for _, extra := range []int{0, 1, 5} {
			frame := []byte("data: " + strings.Repeat("x", maxIncrementalSsePendingBytes-6-len(sep)+extra))
			for split := 0; split <= len(sep); split++ {
				a := newIncrementalSseAnalyzer()
				a.Push(frame)
				a.Push([]byte(sep[:split]))
				a.Push([]byte(sep[split:] + "data: [DONE]\n\n"))
				got := a.Result()
				if got.DroppedOversizedEvent != (extra > 0) || got.HasDataEvent != (extra == 0) || !got.HasDoneMarker || got.PendingBytes != 0 {
					t.Fatalf("separator %q at %d, extra %d: %+v", sep, split, extra, got)
				}
			}
		}
	}
}

func TestIncrementalSseAnalyzerDeltaUsageMatchesFullDecode(t *testing.T) {
	var frames []SseEvent
	a := newIncrementalSseAnalyzer()
	for _, data := range []string{
		`{"id":"chunk","model":"m","choices":[]}`,
		`{"choices":[{"delta":{"content":"ok","error":true}}],"usage":null,"model":"m"}`,
		`{"model":"a\\u0062"}`, `{"model":"a\u0062"}`,
		`{"choices":[],"\u0075sage":{"prompt_tokens":4}}`, `{"usage":false}`,
		`{"type":"response.output_item.done","output_index":1,"item":{"type":"web_search_call","id":"call"}}`,
		`{"usage":{"completion_tokens":7}}`, `{"response":{"model":"next"}}`,
	} {
		a.Push([]byte("data: " + data + "\n\n"))
		frames = append(frames, SseEvent{Data: data})
		if got, want := a.Result().Usage, ParseUsageFromSSEEvents(frames); !reflect.DeepEqual(got, want) {
			t.Fatalf("after %s: got %+v, want %+v", data, got, want)
		}
	}
}

var (
	benchmarkIncrementalSseResult incrementalSseAnalysisResult
	benchmarkFullSseResult        SseParseResult
)

func TestIncrementalSseAnalyzerParsesAcrossChunks(t *testing.T) {
	analyzer := newIncrementalSseAnalyzer()

	analyzer.Push([]byte("data: {\"error\":"))
	analyzer.Push([]byte("\"bad upstream\"}\n\n"))
	analyzer.Push([]byte("data: [DONE]\n\n"))

	result := analyzer.Result()
	if result.EventCount != 2 {
		t.Fatalf("EventCount = %d, want 2", result.EventCount)
	}
	if !result.HasErrorEvent || len(result.ErrorEvents) != 1 {
		t.Fatalf("error events = %#v, want one error event", result.ErrorEvents)
	}
	if !result.HasDoneMarker {
		t.Fatal("HasDoneMarker = false, want true")
	}
	if result.PendingBytes != 0 {
		t.Fatalf("PendingBytes = %d, want 0", result.PendingBytes)
	}
}

func TestIncrementalSseAnalyzerParsesCRLFEvents(t *testing.T) {
	analyzer := newIncrementalSseAnalyzer()

	analyzer.Push([]byte("data: {\"type\":\"response.failed\"}\r\n\r\n"))
	analyzer.Push([]byte("data: [DONE]\r\n\r\n"))

	result := analyzer.Result()
	if result.EventCount != 2 {
		t.Fatalf("EventCount = %d, want 2", result.EventCount)
	}
	if !result.HasErrorEvent {
		t.Fatal("HasErrorEvent = false, want true")
	}
	if !result.HasDoneMarker {
		t.Fatal("HasDoneMarker = false, want true")
	}
	if result.PendingBytes != 0 {
		t.Fatalf("PendingBytes = %d, want 0", result.PendingBytes)
	}
}

func TestIncrementalSseAnalyzerDoesNotRetainCompleteStream(t *testing.T) {
	analyzer := newIncrementalSseAnalyzer()
	chunk := "data: " + strings.Repeat("x", 128) + "\n\n"
	for i := 0; i < 20000; i++ {
		analyzer.Push([]byte(chunk))
	}

	result := analyzer.Result()
	if result.EventCount != 20000 {
		t.Fatalf("EventCount = %d, want 20000", result.EventCount)
	}
	if !result.HasDataEvent {
		t.Fatal("HasDataEvent = false, want true")
	}
	if result.PendingBytes != 0 {
		t.Fatalf("PendingBytes = %d, want 0", result.PendingBytes)
	}
	if len(result.ErrorEvents) != 0 {
		t.Fatalf("ErrorEvents = %#v, want empty", result.ErrorEvents)
	}
}

func TestIncrementalSseAnalyzerDropsOversizedSingleEventAndRecovers(t *testing.T) {
	analyzer := newIncrementalSseAnalyzer()

	analyzer.Push([]byte("data: " + strings.Repeat("x", maxIncrementalSsePendingBytes+128)))
	result := analyzer.Result()
	if !result.DroppedOversizedEvent {
		t.Fatal("DroppedOversizedEvent = false, want true")
	}
	if result.PendingBytes != 0 {
		t.Fatalf("PendingBytes = %d, want 0 after oversized event", result.PendingBytes)
	}

	analyzer.Push([]byte("\n\ndata: ok\n\n"))
	result = analyzer.Result()
	if result.EventCount != 1 {
		t.Fatalf("EventCount = %d, want recovered event count 1", result.EventCount)
	}
	if !result.HasDataEvent {
		t.Fatal("HasDataEvent = false, want true after recovery")
	}
}

func BenchmarkIncrementalSseAnalyzerLargeStream(b *testing.B) {
	raw := buildBenchmarkSseStream(20000, 128)
	chunks := splitBenchmarkChunks(raw, 4096)

	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		analyzer := newIncrementalSseAnalyzer()
		for _, chunk := range chunks {
			analyzer.Push(chunk)
		}
		benchmarkIncrementalSseResult = analyzer.Result()
	}
}

func BenchmarkParseAndAnalyzeSseStreamLargeStream(b *testing.B) {
	raw := buildBenchmarkSseStream(20000, 128)

	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		benchmarkFullSseResult = ParseAndAnalyzeSseStream(raw)
	}
}

func BenchmarkIncrementalSseAnalyzerChatDeltas(b *testing.B) {
	raw := strings.Repeat("data: "+`{"choices":[{"index":0,"delta":{"content":"ordinary text"}}]}`+"\n\n", 20000) +
		"data: {\"choices\":[],\"usage\":{\"total_tokens\":42}}\n\ndata: [DONE]\n\n"
	chunks := splitBenchmarkChunks(raw, 4096)
	b.ReportAllocs()
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		a := newIncrementalSseAnalyzer()
		for _, chunk := range chunks {
			a.Push(chunk)
		}
		benchmarkIncrementalSseResult = a.Result()
	}
}

func buildBenchmarkSseStream(events int, dataBytes int) string {
	event := "data: " + strings.Repeat("x", dataBytes) + "\n\n"
	var raw strings.Builder
	raw.Grow(events * len(event))
	for i := 0; i < events; i++ {
		raw.WriteString(event)
	}
	raw.WriteString("data: [DONE]\n\n")
	return raw.String()
}

func splitBenchmarkChunks(raw string, chunkSize int) [][]byte {
	chunks := make([][]byte, 0, len(raw)/chunkSize+1)
	for len(raw) > 0 {
		n := chunkSize
		if len(raw) < n {
			n = len(raw)
		}
		chunks = append(chunks, []byte(raw[:n]))
		raw = raw[n:]
	}
	return chunks
}
