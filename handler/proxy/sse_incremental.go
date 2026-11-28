package proxyhandler

import (
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/toolusage"
)

const maxIncrementalSsePendingBytes = 1 << 20

type incrementalSseAnalysisResult struct {
	ErrorEvents           []SseEvent
	HasDataEvent          bool
	HasGeneratedOutput    bool
	HasErrorEvent         bool
	HasDoneMarker         bool
	EventCount            int
	PendingBytes          int
	DroppedOversizedEvent bool
	// Usage is the best-effort final usage extracted from SSE data events.
	Usage ParsedUsage
}

type incrementalSseAnalyzer struct {
	timing                *attemptStreamTiming
	tools                 toolusage.Tracker
	onEvent               func(SseEvent)
	onFirstOutput         func()
	pending               string
	skippingOversized     bool
	droppedOversizedEvent bool
	result                incrementalSseAnalysisResult
	usage                 ParsedUsage
}

func newIncrementalSseAnalyzer() *incrementalSseAnalyzer {
	return &incrementalSseAnalyzer{}
}

func (a *incrementalSseAnalyzer) Push(chunk []byte) {
	text := string(chunk)
	for len(text) > 0 {
		if a.skippingOversized {
			boundary := strings.Index(text, "\n\n")
			if boundary < 0 {
				return
			}
			text = text[boundary+2:]
			a.skippingOversized = false
		}

		space := maxIncrementalSsePendingBytes - len(a.pending)
		if space <= 0 {
			a.dropCurrentEvent()
			continue
		}
		if len(text) > space {
			a.pending += text[:space]
			text = text[space:]
			a.drainCompleteEvents()
			if len(a.pending) >= maxIncrementalSsePendingBytes {
				a.dropCurrentEvent()
			}
			continue
		}

		a.pending += text
		text = ""
		a.drainCompleteEvents()
	}
}

func (a *incrementalSseAnalyzer) Result() incrementalSseAnalysisResult {
	result := a.result
	result.PendingBytes = len(a.pending)
	result.DroppedOversizedEvent = a.droppedOversizedEvent
	result.Usage = a.usage
	result.Usage.ToolUsage = a.tools.Snapshot()
	if result.DroppedOversizedEvent {
		result.Usage.invalidForUserBudget = true
	}
	if result.Usage.Source == "" {
		if result.Usage.Found {
			result.Usage.Source = usageSourceUpstream
		} else {
			result.Usage.Source = usageSourceUnknown
		}
	}
	return result
}

func (a *incrementalSseAnalyzer) dropCurrentEvent() {
	a.pending = ""
	a.skippingOversized = true
	a.droppedOversizedEvent = true
}

func (a *incrementalSseAnalyzer) drainCompleteEvents() {
	for {
		boundary, sepLen := nextSseBoundary(a.pending)
		if boundary < 0 {
			return
		}

		block := a.pending[:boundary]
		a.pending = a.pending[boundary+sepLen:]
		if block == "" {
			continue
		}
		ev := parseSseBlock(block)
		if ev == nil {
			continue
		}
		a.recordEvent(*ev)
	}
}

func nextSseBoundary(s string) (int, int) {
	lf := strings.Index(s, "\n\n")
	crlf := strings.Index(s, "\r\n\r\n")
	switch {
	case lf < 0 && crlf < 0:
		return -1, 0
	case lf < 0:
		return crlf, 4
	case crlf < 0:
		return lf, 2
	case crlf < lf:
		return crlf, 4
	default:
		return lf, 2
	}
}

func (a *incrementalSseAnalyzer) recordEvent(ev SseEvent) {
	if a.timing != nil {
		a.timing.observe(ev)
	}
	if a.onEvent != nil {
		a.onEvent(ev)
	}
	if !a.result.HasGeneratedOutput && hasGeneratedSseOutput(ev) {
		a.result.HasGeneratedOutput = true
		if a.onFirstOutput != nil {
			a.onFirstOutput()
			a.onFirstOutput = nil
		}
	}
	a.result.EventCount++
	if ev.Data != "" && ev.Data != "[DONE]" {
		a.result.HasDataEvent = true
		// Best-effort usage extraction without retaining full stream bodies.
		// Later events with usage win (stream-end usage / message_delta / response.completed).
		if looksLikeJSONObject(ev.Data) {
			got := parseUsageWithTracker([]byte(ev.Data), &a.tools)
			a.usage = mergeUsagePreferLater(a.usage, got)
		}
	}
	if IsSseErrorEvent(ev) {
		a.result.HasErrorEvent = true
		a.result.ErrorEvents = append(a.result.ErrorEvents, ev)
	}
	if IsSseDoneMarker(ev) {
		a.result.HasDoneMarker = true
	}
}

// Framing readers already bound and assemble these events. Analyze them
// directly instead of keeping a second pending buffer for base64 image data.
// The final block may be terminated by the reader's verified transport EOF.
func (a *incrementalSseAnalyzer) recordFrames(frames []byte) {
	text := string(frames)
	for len(text) > 0 {
		boundary, sepLen := nextSseBoundary(text)
		if boundary < 0 {
			boundary = len(text)
		}
		if ev := parseSseBlock(text[:boundary]); ev != nil {
			a.recordEvent(*ev)
		}
		text = text[boundary+sepLen:]
	}
}
