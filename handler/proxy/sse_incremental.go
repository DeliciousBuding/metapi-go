package proxyhandler

import (
	"bytes"
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/toolusage"
)

const (
	maxIncrementalSsePendingBytes = 1 << 20
	sseBatchSize                  = 32 << 10
)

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
	pending               []byte
	boundary              sseBoundaryScanner
	skippingOversized     bool
	droppedOversizedEvent bool
	result                incrementalSseAnalysisResult
	usage                 ParsedUsage
}

func newIncrementalSseAnalyzer() *incrementalSseAnalyzer {
	return &incrementalSseAnalyzer{}
}

func (a *incrementalSseAnalyzer) Push(chunk []byte) {
	// Bound the immutable strings backing event callbacks, even if the caller
	// supplies an entire stream in one Push. Never retain its mutable buffer.
	for len(chunk) > 0 {
		n := min(len(chunk), sseBatchSize)
		a.pushChunk(chunk[:n])
		chunk = chunk[n:]
	}
}

func (a *incrementalSseAnalyzer) pushChunk(chunk []byte) {
	var owned string
	for start := 0; start < len(chunk); {
		end := a.boundary.next(chunk[start:])
		n := end
		if n == 0 {
			n = len(chunk) - start
		}
		part := chunk[start : start+n]
		if len(a.pending)+n > maxIncrementalSsePendingBytes {
			a.pending = nil
			a.skippingOversized = true
			a.droppedOversizedEvent = true
		}
		if !a.skippingOversized && (end == 0 || len(a.pending) != 0) {
			a.pending = append(a.pending, part...)
			part = a.pending
		}
		if end == 0 {
			return
		}
		if !a.skippingOversized {
			block := part[:sseBlockLength(part)]
			if !a.countDataLine(block) {
				var text string
				if len(a.pending) > 0 {
					text = string(block)
				} else {
					// Event callbacks may retain their strings beyond this Push.
					if owned == "" {
						owned = string(chunk)
					}
					text = owned[start : start+len(block)]
				}
				if ev, ok := sseBlockEvent(text); ok {
					a.recordEvent(ev)
				}
			}
		}
		a.pending = a.pending[:0]
		if cap(a.pending) > sseBatchSize {
			a.pending = nil
		}
		a.skippingOversized = false
		start += n
	}
}

// A single data field often updates just the aggregate flags. Borrow it in
// place once no callback, output detection, error or meter needs an owned event.
func (a *incrementalSseAnalyzer) countDataLine(block []byte) bool {
	if a.onEvent != nil || a.timing != nil {
		return false
	}
	data, ok := bytes.CutPrefix(block, []byte("data:"))
	if !ok || bytes.IndexByte(data, '\n') >= 0 {
		return false
	}
	data = bytes.TrimPrefix(data, []byte(" "))
	data = bytes.TrimSuffix(data, []byte("\r")) // matches sseBlockEvent
	if len(data) == 0 {
		return true
	}
	i := 0
	skipJSONSpace(data, &i)
	if i < len(data) && data[i] == '{' && (!a.result.HasGeneratedOutput || !ordinarySseDelta(data, a.usage.UpstreamReportedModel)) {
		return false
	}
	a.result.EventCount++
	if string(data) == "[DONE]" {
		a.result.HasDoneMarker = true
	} else {
		a.result.HasDataEvent = true
	}
	return true
}

// A blank line is LF followed by LF or CRLF. Retain only the matched suffix
// across chunks, including while discarding an oversized frame.
type sseBoundaryScanner struct {
	afterLF   bool
	afterLFCR bool
}

func (s *sseBoundaryScanner) next(text []byte) int {
	for start := 0; start < len(text); {
		i := bytes.IndexByte(text[start:], '\n')
		end := len(text)
		if i >= 0 {
			end = start + i
		}
		if end > start {
			s.afterLFCR = s.afterLF && end == start+1 && text[start] == '\r'
			s.afterLF = false
		}
		if i < 0 {
			return 0
		}
		if s.afterLF || s.afterLFCR {
			*s = sseBoundaryScanner{}
			return end + 1
		}
		s.afterLF = true
		start = end + 1
	}
	return 0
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

func nextSseBoundary(s string) (int, int) {
	var scanner sseBoundaryScanner
	data := []byte(s)
	end := scanner.next(data)
	if end == 0 {
		return -1, 0
	}
	start := sseBlockLength(data[:end])
	return start, end - start
}

// Exclude the two line endings at the end of a completed frame.
func sseBlockLength(s []byte) int {
	start := len(s) - 2
	if s[start] == '\r' {
		start--
	}
	if start > 0 && s[start-1] == '\r' {
		start--
	}
	return start
}

func (a *incrementalSseAnalyzer) recordEvent(ev SseEvent) {
	if a.timing != nil {
		a.timing.observe(ev)
	}
	if a.onEvent != nil {
		a.onEvent(ev)
	}
	isError := IsSseErrorEvent(ev)
	object := looksLikeJSONObject(ev.Data)
	if object && !a.result.HasGeneratedOutput && !isError && generatedJSONOutput(ev.Data) {
		a.result.HasGeneratedOutput = true
		if a.onFirstOutput != nil {
			a.onFirstOutput()
			a.onFirstOutput = nil
		}
	}
	a.result.EventCount++
	if isError {
		a.result.HasErrorEvent = true
		a.result.ErrorEvents = append(a.result.ErrorEvents, ev)
	}
	if IsSseDoneMarker(ev) {
		a.result.HasDoneMarker = true
		return
	}
	if ev.Data == "" {
		return
	}
	a.result.HasDataEvent = true
	if !object {
		return
	}
	if !ordinarySseDelta([]byte(ev.Data), a.usage.UpstreamReportedModel) {
		got := parseUsageWithTracker([]byte(ev.Data), &a.tools)
		a.usage = mergeUsagePreferLater(a.usage, got)
	}
}

// These top-level chat delta fields cannot contribute usage or hosted tools.
// Any other member (including escaped names) goes through the protocol parser.
// A repeated unescaped model already recorded in this stream changes nothing.
func ordinarySseDelta(body []byte, reportedModel *string) bool {
	i := 0
	skipJSONSpace(body, &i)
	if i >= len(body) || body[i] != '{' {
		return false
	}
	i++
	for {
		skipJSONSpace(body, &i)
		key, span, ok := scanJSONMember(body, &i)
		if !ok {
			return false
		}
		switch string(key) {
		case "choices", "id", "created", "object", "system_fingerprint", "service_tier":
		case "usage":
			if string(body[span.start:span.end]) != "null" {
				return false
			}
		case "model":
			if reportedModel == nil || strings.Contains(*reportedModel, `\`) || !spanStringEquals(body, span, *reportedModel) {
				return false
			}
		default:
			return false
		}
		skipJSONSpace(body, &i)
		if i >= len(body) {
			return false
		}
		switch body[i] {
		case '}':
			return trailingWhitespaceOnly(body, i+1)
		case ',':
			i++
		default:
			return false
		}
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
		if ev, ok := sseBlockEvent(text[:boundary]); ok {
			a.recordEvent(ev)
		}
		text = text[boundary+sepLen:]
	}
}
