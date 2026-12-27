package admin

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/coder/websocket"
	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/handler/shared"
	"github.com/go-chi/chi/v5"
)

// ---- B2: live ops WebSocket ----

// GET /api/admin/ops/ws?ticket=<one-time ticket> — realtime traffic push.
// Browser WebSocket API cannot set headers, and the master token must never
// ride a URL (server/proxy logs, browser history), so the SPA first mints a
// one-time 60s ticket via POST /api/auth/ws-ticket (cookie-authenticated,
// #1034 session model) and dials with that ticket instead. The legacy
// ?token=<master token> query path is gone for good. The endpoint stays
// mounted OUTSIDE the header-auth admin group; ticket validation happens
// here against the same SessionManager AdminAuth trusts.

// Server pushes one JSON frame per second:

//	{"lifetime": 1234, "uptimeSeconds": 3600, "points": [{"ts":..., "total": 5, "success": 4},...]}

// where points cover the last 300s (zero-filled). `lifetime` is the monotonic
// request counter; `uptimeSeconds` is the process wall-clock runtime — the
// frontend renders the latter as the panel's uptime metric. This instance's
// own traffic only (multi-instance honesty: no cross-instance aggregation).

// RegisterOpsWSRoutes mounts the live ops WebSocket endpoint. sessions may
// be nil (DB-less boot): the endpoint then fails closed.
func RegisterOpsWSRoutes(r chi.Router, cfg *config.Config, sessions *auth.SessionManager) {
	h := &opsWSHandler{sessions: sessions}
	if cfg != nil {
		for _, origin := range cfg.AdminCorsAllowedOrigins {
			h.origins = append(h.origins, strings.TrimSuffix(origin, "/"))
		}
	}
	r.Get("/api/admin/ops/ws", h.serve)
}

type opsWSHandler struct {
	origins  []string
	sessions *auth.SessionManager
}

func (h *opsWSHandler) serve(w http.ResponseWriter, r *http.Request) {
	// Redeem a one-time ticket (#1034). The ticket was minted for a live
	// admin session via POST /api/auth/ws-ticket; it is single-use and
	// 60s-lived, so a leaked URL dies almost immediately and never reveals
	// the master token or the session cookie.
	got := strings.TrimSpace(r.URL.Query().Get("ticket"))
	if h.sessions == nil || got == "" || !h.sessions.ConsumeWSTicket(got) {
		writeJSON(w, http.StatusForbidden, map[string]string{"message": "invalid ticket"})
		return
	}

	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		// The library already accepts the request host. Additional origins
		// must be explicitly configured, including local development UIs.
		OriginPatterns: h.origins,
	})
	if err != nil {
		return // handshake failure already written
	}
	defer conn.CloseNow()

	// This is a server-push endpoint: no client data messages are expected.
	// Keep reading control frames so ping/close handshakes work, and stop
	// pushing immediately when the peer disconnects instead of waiting for
	// the next write to discover it.
	ctx := conn.CloseRead(r.Context())

	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	// Push the first frame immediately so the panel isn't blank.
	if !pushOpsFrame(ctx, conn) {
		return
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !pushOpsFrame(ctx, conn) {
				return
			}
		}
	}
}

// pushOpsFrame writes one snapshot frame; returns false when the peer is gone.
func pushOpsFrame(ctx context.Context, conn *websocket.Conn) bool {
	points, lifetime, uptimeSeconds := shared.RealtimeSnapshot()
	payload := map[string]any{
		"lifetime":      lifetime,
		"uptimeSeconds": uptimeSeconds,
		"points":        points,
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return false
	}
	// Non-blocking write with a context deadline; a slow/closed client just
	// disconnects on timeout.
	ctx2, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	err = conn.Write(ctx2, websocket.MessageText, b)
	return err == nil
}

// constantTimeEqual compares two strings in constant time.
func constantTimeEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
