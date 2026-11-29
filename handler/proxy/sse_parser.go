package proxyhandler

import (
	"strconv"
	"strings"
)

// SseEvent represents a parsed SSE event with its fields.
type SseEvent struct {
	Data  string // joined multi-line data content
	Event string // event type (default: "message")
	ID    string // event ID
	Retry int64  // retry interval in milliseconds (0 = not set)
}

// ParseSseStream parses a raw SSE byte stream into structured events.
//
// SSE protocol (text/event-stream):
// - Events are separated by double newlines (\n\n)
// - Lines starting with "data:" contain event data
// - Lines starting with "event:" set the event type
// - Lines starting with "id:" set the event ID
// - Lines starting with "retry:" set the reconnection time in ms
// - Lines starting with ":" are comments (ignored)
// - Multi-line data: consecutive "data:" lines are joined with "\n"
//
// Returns the remaining incomplete buffer (partial event) for the next call.
func ParseSseStream(raw string) ([]SseEvent, string) {
	// Normalize line endings
	normalized := strings.ReplaceAll(raw, "\r\n", "\n")

	var events []SseEvent
	rest := normalized

	for {
		boundary := strings.Index(rest, "\n\n")
		if boundary < 0 {
			break
		}

		block := rest[:boundary]
		rest = rest[boundary+2:]

		if block == "" {
			continue
		}

		if ev, ok := sseBlockEvent(block); ok {
			events = append(events, ev)
		}
	}

	return events, rest
}

// parseSseBlock parses a single SSE event block (everything between \n\n).
func parseSseBlock(block string) *SseEvent {
	event, ok := sseBlockEvent(block)
	if !ok {
		return nil
	}
	return &event
}

func sseBlockEvent(block string) (SseEvent, bool) {
	var data string
	var dataBuilder strings.Builder
	dataLineCount := 0
	dataBuilderUsed := false
	var eventType string
	var eventID string
	var retry int64

	for len(block) > 0 {
		line := block
		if idx := strings.IndexByte(block, '\n'); idx >= 0 {
			line = block[:idx]
			block = block[idx+1:]
		} else {
			block = ""
		}
		line = strings.TrimSuffix(line, "\r")
		// Skip comment lines
		if strings.HasPrefix(line, ":") {
			continue
		}

		if strings.HasPrefix(line, "data:") {
			dataVal := strings.TrimPrefix(line, "data:")
			dataVal = trimLeadingSpace(dataVal)
			switch dataLineCount {
			case 0:
				data = dataVal
			case 1:
				dataBuilder.WriteString(data)
				dataBuilder.WriteByte('\n')
				dataBuilder.WriteString(dataVal)
				dataBuilderUsed = true
			default:
				dataBuilder.WriteByte('\n')
				dataBuilder.WriteString(dataVal)
			}
			dataLineCount++
		} else if strings.HasPrefix(line, "event:") {
			eventVal := strings.TrimPrefix(line, "event:")
			eventType = strings.TrimSpace(eventVal)
		} else if strings.HasPrefix(line, "id:") {
			idVal := strings.TrimPrefix(line, "id:")
			eventID = strings.TrimSpace(idVal)
		} else if strings.HasPrefix(line, "retry:") {
			retryVal := strings.TrimPrefix(line, "retry:")
			if v, err := strconv.ParseInt(strings.TrimSpace(retryVal), 10, 64); err == nil {
				retry = v
			}
		}
	}

	if dataBuilderUsed {
		data = dataBuilder.String()
	}

	// An event block is valid if it has either data or a named event type
	if data == "" && eventType == "" {
		return SseEvent{}, false
	}

	if eventType == "" {
		eventType = "message"
	}

	return SseEvent{
		Data:  data,
		Event: eventType,
		ID:    eventID,
		Retry: retry,
	}, true
}

// trimLeadingSpace removes a single leading space if present (SSE spec: colon+space).
func trimLeadingSpace(s string) string {
	if len(s) > 0 && s[0] == ' ' {
		return s[1:]
	}
	return s
}
