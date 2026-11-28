package proxyhandler

import (
	"encoding/json"
	"log/slog"
	"strings"
)

// SseParseResult contains the parsed events and aggregate state.
type SseParseResult struct {
	Events        []SseEvent
	HasDataEvent  bool // at least one event with non-empty data
	HasErrorEvent bool // at least one event with error-type data
	HasDoneMarker bool // at least one [DONE] event
}

// IsSseErrorEvent checks if an SSE event's data payload represents an error.
// Detects JSON objects containing non-null "error" keys at the top level, or error
// event types like "response.failed", "error".
func IsSseErrorEvent(ev SseEvent) bool {
	if ev.Event == "error" || ev.Event == "response.failed" {
		return true
	}

	if ev.Data == "" || ev.Data == "[DONE]" {
		return false
	}
	if !looksLikeJSONObject(ev.Data) {
		return false
	}

	// Try to parse data as JSON and check for error structure
	var parsed map[string]interface{}
	if err := json.Unmarshal([]byte(ev.Data), &parsed); err != nil {
		return false
	}

	if parsed["error"] != nil {
		return true
	}

	// Check for type: "error" field
	if typ, ok := parsed["type"].(string); ok {
		return typ == "error" || typ == "response.failed"
	}

	return false
}

func looksLikeJSONObject(s string) bool {
	s = strings.TrimLeft(s, " \t\r\n")
	return strings.HasPrefix(s, "{")
}

// IsSseDoneMarker checks if an SSE event is a [DONE] marker.
func IsSseDoneMarker(ev SseEvent) bool {
	return ev.Data == "[DONE]"
}

// BuildSseParseResult aggregates parse state from parsed events.
func BuildSseParseResult(events []SseEvent) SseParseResult {
	result := SseParseResult{
		Events: events,
	}

	for _, ev := range events {
		if ev.Data != "" && ev.Data != "[DONE]" {
			result.HasDataEvent = true
		}
		if IsSseErrorEvent(ev) {
			result.HasErrorEvent = true
		}
		if IsSseDoneMarker(ev) {
			result.HasDoneMarker = true
		}
	}

	return result
}

// ParseAndAnalyzeSseStream parses an SSE stream and returns the aggregate result.
// Convenience wrapper around ParseSseStream + BuildSseParseResult.
func ParseAndAnalyzeSseStream(raw string) SseParseResult {
	events, _ := ParseSseStream(raw)
	return BuildSseParseResult(events)
}

// LogSseErrorEvents logs each SSE error event at WARN level.
func LogSseErrorEvents(events []SseEvent) {
	for _, ev := range events {
		if IsSseErrorEvent(ev) {
			slog.Warn("SSE error event detected",
				"event_type", ev.Event,
				"event_id", ev.ID,
				"data", ev.Data,
			)
		}
	}
}
