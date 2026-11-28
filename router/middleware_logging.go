package router

import (
	"bufio"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// RequestLogger logs every incoming request using slog after it completes,
// including status, duration, and bytes written for latency/error triage.
// Includes request_id for log correlation when RequestID middleware is active.
// Equivalent to TS Fastify `logger: true`, extended with outcome fields.
func RequestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		reqID := middleware.GetReqID(r.Context())
		sw := &statusRecorder{
			WrapResponseWriter: middleware.NewWrapResponseWriter(w, r.ProtoMajor),
		}
		next.ServeHTTP(sw, r)

		status := sw.Status()
		if status == 0 {
			status = http.StatusOK
		}
		slog.Debug("request",
			"method", r.Method,
			"path", r.URL.Path,
			"remote", r.RemoteAddr,
			"request_id", reqID,
			"status", status,
			"bytes", sw.BytesWritten(),
			"duration_ms", float64(time.Since(start).Microseconds())/1000.0,
		)
	})
}

// statusRecorder wraps a chi WrapResponseWriter and forwards the optional
// http.ResponseWriter interfaces that chi's interface does not expose. The
// proxy SSE path arms and clears the connection write deadline per chunk via
// SetWriteDeadline (handler/proxy/upstream_stream.go), SSE needs Flush, and
// WebSocket upgrades need Hijack — dropping any of these would silently break
// streaming.
type statusRecorder struct {
	middleware.WrapResponseWriter
}

func (s *statusRecorder) Flush() {
	_ = s.FlushError()
}

func (s *statusRecorder) FlushError() error {
	if s.Status() == 0 {
		s.WriteHeader(http.StatusOK)
	}
	return http.NewResponseController(s.Unwrap()).Flush()
}

func (s *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := s.WrapResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("statusRecorder: underlying writer does not support hijacking")
}

func (s *statusRecorder) ReadFrom(r io.Reader) (int64, error) {
	if rf, ok := s.WrapResponseWriter.(io.ReaderFrom); ok {
		return rf.ReadFrom(r)
	}
	return io.Copy(s.WrapResponseWriter, r)
}

func (s *statusRecorder) SetWriteDeadline(t time.Time) error {
	return http.NewResponseController(s.Unwrap()).SetWriteDeadline(t)
}

// Recoverer catches panics, logs the panic + stack via slog (with request_id
// for correlation), and returns 500. Equivalent to chi middleware.Recoverer but
// keeps panic diagnostics in the structured log instead of stderr.
func Recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rv := recover(); rv != nil {
				if rv == http.ErrAbortHandler {
					panic(rv)
				}
				if observer, ok := w.(interface{ ObserveProxyPanic() }); ok {
					observer.ObserveProxyPanic()
				}
				slog.Error("panic recovered",
					"panic", rv,
					"method", r.Method,
					"path", r.URL.Path,
					"request_id", middleware.GetReqID(r.Context()),
					"stack", string(debug.Stack()),
				)
				http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
