// metapi-go/auth — server-side admin sessions (#1034 session model).
//
// The admin UI no longer persists the master token (config.AuthToken) in the
// browser. Login exchanges the master token for a random session credential
// carried in an HttpOnly, SameSite=Strict cookie; only the SHA-256 hash of
// the credential is persisted (admin_sessions, migration sc2_026). Sessions
// slide on activity and die on logout/revocation/expiry.
//
// The master token itself stays valid as a Bearer API credential (dual-track
// in AdminAuth) so external scripts/automation keep working; the UI simply
// never stores it client-side anymore.
//
// GC policy (kept deliberately simple): expired rows are purged lazily on
// validate and opportunistically on every new login. Session rows are tiny
// and login is rate-limited, so no scheduler job is warranted.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

// wsTicketTTL bounds how long a one-time WebSocket ticket stays redeemable.
const wsTicketTTL = 60 * time.Second

// Session is one admin_sessions row (timestamps parsed to time.Time).
type Session struct {
	// TokenHash is the SHA-256 hex of the session credential; the raw
	// credential never exists server-side after issuance. Doubles as the
	// stable, non-reversible audit actor id.
	TokenHash  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time
	ClientIP   string
	UserAgent  string
}

// SessionManager owns server-side admin session lifecycle (create / validate
// / revoke) plus one-time WebSocket tickets. A nil *SessionManager is valid
// and fails closed (no sessions, no tickets) so tests and DB-less boots keep
// working without special casing.
type SessionManager struct {
	db  *store.DB
	ttl time.Duration

	mu      sync.Mutex
	tickets map[string]time.Time // ticket -> expiry (wall clock)
}

// NewSessionManager builds a session manager over the store. db == nil
// returns nil (callers must treat a nil manager as "sessions unavailable").
// ttl <= 0 falls back to 12h so a misconfig can never mint eternal sessions.
func NewSessionManager(db *store.DB, ttl time.Duration) *SessionManager {
	if db == nil {
		return nil
	}
	if ttl <= 0 {
		ttl = 12 * time.Hour
	}
	return &SessionManager{
		db:      db,
		ttl:     ttl,
		tickets: make(map[string]time.Time),
	}
}

// TTL returns the sliding session lifetime.
func (sm *SessionManager) TTL() time.Duration {
	if sm == nil {
		return 0
	}
	return sm.ttl
}

func hashSessionToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func randomHex(nBytes int) (string, error) {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("auth: session randomness: %w", err)
	}
	return hex.EncodeToString(buf), nil
}

// ---------------------------------------------------------------------------
// One-time WebSocket tickets.
//
// Browser WebSockets cannot set headers, and the master token must not ride
// the URL (server logs, proxy logs, browser history). After login the SPA
// POSTs /api/auth/ws-ticket (cookie-authenticated) and dials the WS with the
// returned ticket. Tickets are single-use, 60s-lived, and in-memory: they
// are meaningless after a restart, which is exactly the desired blast radius.
// ---------------------------------------------------------------------------

// IssueWSTicket mints a one-time ticket for the realtime ops WebSocket.
func (sm *SessionManager) IssueWSTicket() (string, time.Duration) {
	if sm == nil {
		return "", 0
	}
	raw, err := randomHex(16)
	if err != nil {
		return "", 0
	}
	now := time.Now()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	// Lazy sweep keeps the map bounded without a background goroutine.
	for ticket, expiry := range sm.tickets {
		if now.After(expiry) {
			delete(sm.tickets, ticket)
		}
	}
	sm.tickets[raw] = now.Add(wsTicketTTL)
	return raw, wsTicketTTL
}

// ConsumeWSTicket redeems a ticket exactly once. Unknown, expired, or
// already-consumed tickets return false.
func (sm *SessionManager) ConsumeWSTicket(ticket string) bool {
	if sm == nil || strings.TrimSpace(ticket) == "" {
		return false
	}
	now := time.Now()
	sm.mu.Lock()
	defer sm.mu.Unlock()
	expiry, ok := sm.tickets[ticket]
	if !ok {
		return false
	}
	// Always consumed: replaying an expired ticket must not get a second
	// chance if a re-issue collides on the same random value (astronomically
	// unlikely, but the delete is free).
	delete(sm.tickets, ticket)
	return now.Before(expiry) || now.Equal(expiry)
}

// constantTimeTokenEqual compares two tokens without leaking length or
// prefix timing: both sides are hashed first, then compared in constant time.
func constantTimeTokenEqual(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}
