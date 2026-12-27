package proxyhandler

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"

	"github.com/deliciousbuding/metapi-go/proxy"
	transformshared "github.com/deliciousbuding/metapi-go/transform/shared"
)

func nativeTerminalProtocol(path string) transformshared.NativeTerminalProtocol {
	endpoint, ok := proxy.EndpointFromPath(path)
	if !ok {
		return 0
	}
	switch endpoint {
	case proxy.EndpointChat:
		return transformshared.NativeChatCompletions
	case proxy.EndpointMessages:
		return transformshared.NativeMessages
	case proxy.EndpointResponses:
		return transformshared.NativeResponses
	default:
		return 0
	}
}

// This reader sits after decoding and the existing upstream idle guard. It holds
// at most one bounded SSE frame, preserves untouched framing/metadata verbatim,
// and never appends a terminal event at EOF or hides an underlying read error.
type nativeTerminalBody struct {
	io.ReadCloser
	normalizer    transformshared.NativeTerminalStream
	responseModel string
	original      *incrementalSseAnalyzer
	timing        *attemptStreamTiming
	analysis      *incrementalSseAnalyzer
	frameLimit    int64
	boundaryScan  int
	pending       []byte
	output        []byte
	end           error
	passthrough   bool
	// Completion is independent of tool-stop repair and public model mapping.
	// Gemini reports completion per candidate instead of a stream terminator.
	completionProtocol proxy.UpstreamEndpoint
	terminalSeen       bool
	terminalFailed     bool
	allowEmptyTerminal bool
	nextSequence       int64
	finishedChoices    map[int]bool
	finishedCandidates int
	readBuf            [4096]byte
}

func withNativeTerminalBody(body io.ReadCloser, path string, responseModels ...string) io.ReadCloser {
	model := ""
	if len(responseModels) > 0 {
		model = responseModels[0]
	}
	protocol := nativeTerminalProtocol(path)
	completion, _ := proxy.EndpointFromPath(path)
	if protocol == 0 && completion != proxy.EndpointGemini {
		completion = ""
	}
	if model == "" && completion == "" {
		return body
	}
	result := &nativeTerminalBody{ReadCloser: body, normalizer: transformshared.NativeTerminalStream{Protocol: protocol}, responseModel: model, completionProtocol: completion}
	if model != "" {
		result.original = newIncrementalSseAnalyzer()
	}
	return result
}

func (b *nativeTerminalBody) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	frameLimit := b.frameLimit
	if frameLimit <= 0 {
		frameLimit = maxIncrementalSsePendingBytes
	}
	for len(b.output) == 0 {
		if b.end != nil {
			return 0, b.end
		}
		n, err := b.ReadCloser.Read(b.readBuf[:])
		if b.passthrough {
			b.output = append(b.output, b.readBuf[:n]...)
		} else {
			b.pending = append(b.pending, b.readBuf[:n]...)
			for {
				boundary, sepLen := nextSseBoundary(string(b.pending[b.boundaryScan:]))
				if boundary < 0 {
					b.boundaryScan = max(len(b.pending)-3, 0)
					break
				}
				boundary += b.boundaryScan
				if int64(boundary) > frameLimit {
					if b.responseModel != "" {
						b.end = fmt.Errorf("SSE frame exceeds model mapping buffer limit")
						b.pending = nil
						break
					}
					b.output = append(b.output, b.pending...)
					b.pending = nil
					b.passthrough = true
					break
				}
				block := b.pending[:boundary]
				b.output = append(b.output, b.normalizeBlock(block)...)
				b.output = append(b.output, b.pending[boundary:boundary+sepLen]...)
				b.pending = b.pending[boundary+sepLen:]
				b.boundaryScan = 0
			}
			if int64(len(b.pending)) > frameLimit {
				if b.responseModel != "" {
					b.end = fmt.Errorf("SSE frame exceeds model mapping buffer limit")
					b.pending = nil
					continue
				}
				// Stop normalizing after an oversized frame: client-visible bytes and
				// the existing analyzer's oversized/error verdict remain authoritative.
				b.output = append(b.output, b.pending...)
				b.pending = nil
				b.passthrough = true
			}
		}
		if err != nil {
			if b.completionProtocol == proxy.EndpointGemini || b.responseModel != "" && err == io.EOF {
				// A complete Gemini usage event may lack its final blank line,
				// even when the underlying read ended with a transport error.
				b.output = append(b.output, b.normalizeBlock(b.pending)...)
			} else {
				if err == io.EOF {
					b.observeTerminalEvent(parseSseBlock(string(b.pending)))
				}
				b.output = append(b.output, b.pending...)
			}
			b.pending = nil
			b.end = err
			if err == io.EOF && b.completionProtocol == proxy.EndpointGemini && (b.passthrough || b.terminalFailed || !b.terminalSeen) {
				b.end = fmt.Errorf("invalid Gemini stream or missing candidate finishReason")
			} else if err == io.EOF && b.completionProtocol != "" && (!b.terminalSeen || b.terminalFailed) {
				b.end = fmt.Errorf("native %s stream ended without a successful terminal event", b.completionProtocol)
			}
		}
		if n == 0 && err == nil {
			return 0, nil
		}
	}
	n := copy(p, b.output)
	b.output = b.output[n:]
	return n, nil
}

func (b *nativeTerminalBody) normalizeBlock(block []byte) []byte {
	event := parseSseBlock(string(block))
	if event != nil {
		if b.timing != nil {
			b.timing.observe(*event)
		}
		if b.original != nil {
			b.original.recordEvent(*event)
		}
		if b.analysis != nil {
			b.analysis.recordEvent(*event)
		}
	}
	b.observeTerminalEvent(event)
	if event == nil || event.Data == "" || b.normalizer.Protocol == 0 && b.responseModel == "" {
		return block
	}
	raw := []byte(event.Data)
	normalized := raw
	if b.normalizer.Protocol != 0 {
		normalized = b.normalizer.AddData(raw)
	}
	normalized = restoreDownstreamResponseModel(normalized, b.responseModel)
	if bytes.Equal(normalized, raw) {
		return block
	}
	return replaceSSEBlockData(block, normalized)
}

func (b *nativeTerminalBody) observeTerminalEvent(event *SseEvent) {
	if b.completionProtocol == "" || event == nil {
		return
	}
	if b.completionProtocol == proxy.EndpointChat && strings.TrimSpace(event.Data) == "[DONE]" {
		// [DONE] closes the stream; a choice still needs its finish_reason.
		if !b.terminalSeen {
			for _, finished := range b.finishedChoices {
				b.terminalFailed = b.terminalFailed || !finished
			}
		}
		b.terminalSeen = true
		return
	}
	// The existing SSE error analyzer owns provider errors. Treat the event as
	// terminal so EOF does not add a duplicate error frame. IsSseErrorEvent
	// separately marks the request failed, including response.failed.
	if IsSseErrorEvent(*event) {
		b.terminalSeen = true
		return
	}
	if b.completionProtocol == proxy.EndpointGemini {
		b.observeGemini(event.Data)
		return
	}
	var payload struct {
		Type           string `json:"type"`
		SequenceNumber *int64 `json:"sequence_number"`
		Choices        []struct {
			Index        int    `json:"index"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Response struct {
			Status string `json:"status"`
		} `json:"response"`
	}
	err := json.Unmarshal([]byte(event.Data), &payload)
	kind := event.Event
	if err == nil && payload.Type != "" {
		kind = payload.Type
	}
	if err != nil {
		return
	}
	if b.completionProtocol == proxy.EndpointResponses && payload.SequenceNumber != nil {
		b.nextSequence = *payload.SequenceNumber + 1
	}
	if b.completionProtocol == proxy.EndpointChat {
		for _, choice := range payload.Choices {
			if b.finishedChoices == nil {
				b.finishedChoices = make(map[int]bool)
			}
			b.finishedChoices[choice.Index] = b.finishedChoices[choice.Index] || strings.TrimSpace(choice.FinishReason) != ""
		}
		return
	}
	switch b.completionProtocol {
	case proxy.EndpointMessages:
		if kind == "message_stop" {
			b.terminalSeen = true
		}
	case proxy.EndpointResponses:
		if kind == "response.completed" {
			b.terminalSeen = true
			if payload.Response.Status != "" && payload.Response.Status != "completed" {
				b.terminalFailed = true
			}
		} else if kind == "response.incomplete" {
			b.terminalSeen = true
			b.allowEmptyTerminal = payload.Response.Status == "incomplete"
			b.terminalFailed = !b.allowEmptyTerminal
		}
	}
}

// Gemini has no stream-wide terminator. A blocked prompt can stand alone,
// otherwise each observed candidate must finish, even across separate frames.
func (b *nativeTerminalBody) observeGemini(data string) {
	data = strings.TrimSpace(data)
	if data == "" || data == "[DONE]" || data[0] != '{' && data[0] != '[' {
		return
	}
	var payload struct {
		Candidates []struct {
			Index        *int   `json:"index"`
			FinishReason string `json:"finishReason"`
		} `json:"candidates"`
		PromptFeedback struct {
			BlockReason        string `json:"blockReason"`
			BlockReasonMessage string `json:"blockReasonMessage"`
			SafetyRatings      []struct {
				Blocked bool `json:"blocked"`
			} `json:"safetyRatings"`
		} `json:"promptFeedback"`
	}
	if json.Unmarshal([]byte(data), &payload) != nil {
		b.terminalFailed = true
		return
	}
	if len(payload.Candidates) == 0 {
		if len(b.finishedChoices) != 0 || b.terminalSeen {
			return
		}
		feedback := payload.PromptFeedback
		reason := strings.TrimSpace(feedback.BlockReason)
		blocked := reason != "" && reason != "BLOCK_REASON_UNSPECIFIED"
		for _, rating := range feedback.SafetyRatings {
			blocked = blocked || rating.Blocked
		}
		b.terminalSeen = blocked || strings.TrimSpace(feedback.BlockReasonMessage) != ""
		b.allowEmptyTerminal = b.terminalSeen
		return
	}

	// Missing indices default to the position in this frame. Reserve explicit
	// indices first, so a later explicit zero cannot close an implicit sibling.
	used := make([]bool, len(payload.Candidates))
	for _, candidate := range payload.Candidates {
		if candidate.Index == nil {
			continue
		}
		index := *candidate.Index
		if index < 0 {
			b.terminalFailed = true
			return
		}
		if index < len(used) {
			used[index] = true
		}
	}
	if b.finishedChoices == nil {
		b.finishedChoices = make(map[int]bool)
		b.allowEmptyTerminal = false
	}
	next := 0
	for position, candidate := range payload.Candidates {
		index := position
		if candidate.Index != nil {
			index = *candidate.Index
		} else {
			if used[index] {
				for used[next] {
					next++
				}
				index = next
			}
			used[index] = true
		}
		if b.finishedChoices[index] {
			continue
		}
		reason := strings.TrimSpace(candidate.FinishReason)
		b.finishedChoices[index] = reason != "" && reason != "FINISH_REASON_UNSPECIFIED"
		if b.finishedChoices[index] {
			b.finishedCandidates++
			b.allowEmptyTerminal = b.allowEmptyTerminal || reason != "STOP"
		}
	}
	b.terminalSeen = b.finishedCandidates == len(b.finishedChoices)
}

func replaceSSEBlockData(block, normalized []byte) []byte {
	// Only the data field changes. Comments, event/id/retry and line endings
	// retain their original order. A multiline JSON payload may become one line.
	lines := bytes.Split(block, []byte("\n"))
	out := make([][]byte, 0, len(lines))
	replaced := false
	for _, line := range lines {
		if !bytes.HasPrefix(line, []byte("data:")) {
			out = append(out, line)
			continue
		}
		if replaced {
			continue
		}
		replaced = true
		next := append([]byte("data: "), normalized...)
		if bytes.HasSuffix(line, []byte("\r")) {
			next = append(next, '\r')
		}
		out = append(out, next)
	}
	if !replaced {
		return block
	}
	return bytes.Join(out, []byte("\n"))
}

func replaceSSEBlockEvent(block []byte, kind string) []byte {
	lines := bytes.Split(block, []byte("\n"))
	out := make([][]byte, 0, len(lines))
	replaced := false
	for _, line := range lines {
		if !bytes.HasPrefix(line, []byte("event:")) {
			out = append(out, line)
			continue
		}
		if replaced {
			continue
		}
		next := []byte("event: " + kind)
		if bytes.HasSuffix(line, []byte("\r")) {
			next = append(next, '\r')
		}
		out = append(out, next)
		replaced = true
	}
	if !replaced {
		ending := "\n"
		if bytes.Contains(block, []byte("\r\n")) {
			ending = "\r\n"
		}
		return append([]byte("event: "+kind+ending), block...)
	}
	return bytes.Join(out, []byte("\n"))
}

func normalizeNativeTerminalResponse(resp *http.Response, body []byte, path string) []byte {
	protocol := nativeTerminalProtocol(path)
	mediaType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if protocol == 0 || err != nil || (mediaType != "application/json" && !strings.HasSuffix(mediaType, "+json")) || strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Disposition")), "attachment") {
		return body
	}
	normalized := transformshared.NormalizeNativeTerminalJSON(body, protocol)
	if !bytes.Equal(normalized, body) {
		// Original validators and lengths describe different response bytes.
		resp.Header.Del("Content-Length")
		resp.Header.Del("ETag")
		resp.Header.Del("Content-MD5")
		resp.Header.Del("Digest")
	}
	return normalized
}
