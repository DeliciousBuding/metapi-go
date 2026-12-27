// Package proxybody prepares compressed JSON for proxy admission and handlers.
package proxybody

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"

	"github.com/andybalholm/brotli"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/klauspost/compress/zstd"
)

// EncodedJSON follows the proxy's JSON default for requests without a media
// type. Leave multipart, binary uploads and WebSocket handshakes alone.
func EncodedJSON(r *http.Request) bool {
	if r.Method != http.MethodPost || len(r.Header.Values("Content-Encoding")) == 0 || r.URL.Path == "/v1/files" {
		return false
	}
	media, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
	media = strings.ToLower(strings.TrimSpace(media))
	return media == "" || media == "application/json" || strings.HasSuffix(media, "+json")
}

type limitedBody struct {
	io.ReadCloser
	limit int64
}

// Limit preserves the router's path-specific wire limit for each decoding
// stage. Decoding itself waits for successful credential and IP checks.
func Limit(w http.ResponseWriter, r *http.Request, limit int64) {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if EncodedJSON(r) {
		r.Body = limitedBody{r.Body, limit}
	}
}

type Failure struct {
	Status  int
	Code    string
	Message string
}

var (
	tooLarge    = &Failure{413, "request_too_large", "request body too large"}
	invalid     = &Failure{400, "invalid_request_body", "invalid compressed request or JSON body"}
	unsupported = &Failure{415, "unsupported_content_encoding", "unsupported Content-Encoding"}
)

// Decode normalizes the entire representation before any quota or TPM peek.
// Check the complete encoding list before opening a decoder or reading input.
func Decode(r *http.Request) *Failure {
	const maxLayers = 4
	var codecs []string
	for _, value := range r.Header.Values("Content-Encoding") {
		for item := range strings.SplitSeq(value, ",") {
			if len(codecs) == maxLayers {
				return tooLarge
			}
			codec := strings.ToLower(strings.TrimSpace(item))
			switch codec {
			case "gzip", "x-gzip", "deflate", "br", "zstd", "identity":
				codecs = append(codecs, codec)
			default:
				return unsupported
			}
		}
	}
	body, ok := r.Body.(limitedBody)
	if !ok {
		// Standalone proxy handlers may run without the outer router.
		limit := config.DefaultRequestBodyLimit
		if cfg := config.GetSafe(); cfg != nil && cfg.RequestBodyLimit > 0 {
			limit = cfg.RequestBodyLimit
		}
		body = limitedBody{http.MaxBytesReader(nil, r.Body, int64(limit)), int64(limit)}
	}
	if r.ContentLength > body.limit {
		return tooLarge
	}
	raw, err := decodeLayers(body, codecs)
	if err != nil {
		var size *http.MaxBytesError
		var timeout net.Error
		switch {
		case errors.As(err, &size), errors.Is(err, zstd.ErrWindowSizeExceeded), errors.Is(err, zstd.ErrDecoderSizeExceeded):
			return tooLarge
		case errors.As(err, &timeout) && timeout.Timeout():
			return &Failure{408, "request_body_timeout", "request body read timed out"}
		default:
			return invalid
		}
	}
	if !json.Valid(raw) || bytes.TrimSpace(raw)[0] != '{' {
		return invalid
	}
	_ = r.Body.Close()
	r.Body = decodedBody{bytes.NewBuffer(raw)}
	r.GetBody = nil
	r.ContentLength = int64(len(raw))
	r.TransferEncoding = nil
	r.Header.Del("Content-Encoding")
	r.Header.Del("Content-Length")
	r.Header.Del("Transfer-Encoding")
	return nil
}

type decodedBody struct{ *bytes.Buffer }

func (decodedBody) Close() error { return nil }

// ReadAll lets handlers consume the decoded buffer without a second full copy.
func ReadAll(r *http.Request) ([]byte, error) {
	if b, ok := r.Body.(decodedBody); ok {
		return b.Next(b.Len()), nil
	}
	return io.ReadAll(r.Body)
}

func decodeLayers(body limitedBody, codecs []string) ([]byte, error) {
	var src io.Reader = body
	var inputs []*bufio.Reader
	for i := len(codecs) - 1; i >= 0; i-- {
		if codecs[i] == "identity" {
			continue
		}
		in := bufio.NewReader(src)
		inputs = append(inputs, in)
		var err error
		switch codecs[i] {
		case "gzip", "x-gzip":
			src, err = gzip.NewReader(in)
		case "deflate":
			src, err = zlib.NewReader(in)
		case "br":
			src = brotli.NewReader(in)
		case "zstd":
			// HTTP zstd uses at most an 8 MiB history window (RFC 9659).
			// A synchronous decoder also avoids speculative reads.
			const maxWindow = 8 << 20
			var dec *zstd.Decoder
			dec, err = zstd.NewReader(in, zstd.WithDecoderConcurrency(1),
				zstd.WithDecoderMaxMemory(uint64(min(maxWindow, max(body.limit, zstd.MinWindowSize)))))
			if err == nil {
				src = dec.IOReadCloser()
			}
		}
		if err != nil {
			return nil, err
		}
		if closer, ok := src.(io.Closer); ok {
			defer closer.Close()
		}
		src = http.MaxBytesReader(nil, io.NopCloser(src), body.limit)
	}
	raw, err := io.ReadAll(src)
	if err != nil {
		return nil, err
	}
	// In particular zlib stops after one member. Demand EOF at every
	// boundary so trailing bytes or an outer checksum error cannot be lost.
	for i := len(inputs) - 1; i >= 0; i-- {
		if _, err := inputs[i].Peek(1); err != io.EOF {
			if err == nil {
				err = errors.New("trailing compressed data")
			}
			return nil, err
		}
	}
	return raw, nil
}
