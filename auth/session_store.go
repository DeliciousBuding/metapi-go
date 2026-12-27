package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// sessionTimeFormat is the fixed-precision RFC3339-UTC layout stored in
// admin_sessions. Fixed precision keeps lexicographic order == chronological
// order in both SQLite and PostgreSQL (the expiry sweep relies on it).
const sessionTimeFormat = "2006-01-02T15:04:05Z"

func nowSessionTime() time.Time {
	return time.Now().UTC().Truncate(time.Second)
}

func formatSessionTime(t time.Time) string {
	return t.UTC().Format(sessionTimeFormat)
}

func parseSessionTime(s string) time.Time {
	t, err := time.Parse(sessionTimeFormat, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// Create issues a new session and returns the raw cookie credential (shown to
// the client exactly once, inside Set-Cookie). Expired rows are purged on the
// same statement budget (lazy GC, see package doc).
func (sm *SessionManager) Create(ctx context.Context, clientIP, userAgent string) (string, *Session, error) {
	if sm == nil {
		return "", nil, errors.New("auth: session store unavailable")
	}
	raw, err := randomHex(32)
	if err != nil {
		return "", nil, err
	}
	now := nowSessionTime()
	sess := &Session{
		TokenHash:  hashSessionToken(raw),
		CreatedAt:  now,
		LastSeenAt: now,
		ExpiresAt:  now.Add(sm.ttl),
		ClientIP:   clientIP,
		UserAgent:  userAgent,
	}
	// GC first so a login burst cannot pile stale rows behind the new one.
	if _, err := sm.db.ExecContext(ctx,
		`DELETE FROM admin_sessions WHERE expires_at <= ?`,
		formatSessionTime(now)); err != nil {
		return "", nil, fmt.Errorf("auth: session gc: %w", err)
	}
	if _, err := sm.db.ExecContext(ctx,
		`INSERT INTO admin_sessions (token_hash, created_at, last_seen_at, expires_at, client_ip, user_agent) VALUES (?, ?, ?, ?, ?, ?)`,
		sess.TokenHash,
		formatSessionTime(sess.CreatedAt),
		formatSessionTime(sess.LastSeenAt),
		formatSessionTime(sess.ExpiresAt),
		nullString(sess.ClientIP),
		nullString(sess.UserAgent),
	); err != nil {
		return "", nil, fmt.Errorf("auth: session create: %w", err)
	}
	return raw, sess, nil
}

// Validate returns (nil, nil) for missing, expired or revoked credentials.
// Store failures must not look like expiry or authorize an unconfirmed session.
func (sm *SessionManager) Validate(ctx context.Context, rawToken string) (*Session, error) {
	if strings.TrimSpace(rawToken) == "" {
		return nil, nil
	}
	if sm == nil {
		return nil, errors.New("auth: session store unavailable")
	}
	hash := hashSessionToken(rawToken)
	var createdAt, lastSeenAt, expiresAt, clientIP, userAgent string
	err := sm.db.QueryRowxContext(ctx,
		`SELECT created_at, last_seen_at, expires_at, COALESCE(client_ip, ''), COALESCE(user_agent, '') FROM admin_sessions WHERE token_hash = ?`,
		hash).Scan(&createdAt, &lastSeenAt, &expiresAt, &clientIP, &userAgent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("auth: session lookup: %w", err)
	}
	now := nowSessionTime()
	expires, err := time.Parse(sessionTimeFormat, expiresAt)
	if err != nil {
		return nil, fmt.Errorf("auth: session expiry: %w", err)
	}
	if !now.Before(expires) {
		// Lazy GC: the row is dead, drop it.
		_, _ = sm.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, hash)
		return nil, nil
	}
	slid := now.Add(sm.ttl)
	result, err := sm.db.ExecContext(ctx,
		`UPDATE admin_sessions SET last_seen_at = ?, expires_at = ? WHERE token_hash = ?`,
		formatSessionTime(now), formatSessionTime(slid), hash)
	if err != nil {
		return nil, fmt.Errorf("auth: session refresh: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return nil, fmt.Errorf("auth: session refresh count: %w", err)
	}
	if n != 1 {
		// Revocation between the lookup and the slide wins.
		return nil, nil
	}
	return &Session{
		TokenHash:  hash,
		CreatedAt:  parseSessionTime(createdAt),
		LastSeenAt: now,
		ExpiresAt:  slid,
		ClientIP:   clientIP,
		UserAgent:  userAgent,
	}, nil
}

// Revoke deletes the session behind a raw cookie credential (logout). Unknown
// tokens are a no-op so logout stays idempotent.
func (sm *SessionManager) Revoke(ctx context.Context, rawToken string) error {
	if strings.TrimSpace(rawToken) == "" {
		return nil
	}
	if sm == nil {
		return errors.New("auth: session store unavailable")
	}
	_, err := sm.db.ExecContext(ctx, `DELETE FROM admin_sessions WHERE token_hash = ?`, hashSessionToken(rawToken))
	return err
}

// RevokeAll invalidates every session in the manager's database.
func (sm *SessionManager) RevokeAll(ctx context.Context) error {
	if sm == nil {
		return errors.New("auth: session store unavailable")
	}
	return RevokeAllAdminSessions(ctx, sm.db)
}

// RevokeAllAdminSessions also accepts the transaction persisting the new master token.
func RevokeAllAdminSessions(ctx context.Context, exec interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}) error {
	_, err := exec.ExecContext(ctx, `DELETE FROM admin_sessions`)
	return err
}

// Count returns the number of live (unexpired) sessions; used by tests and
// future diagnostics surfaces.
func (sm *SessionManager) Count(ctx context.Context) int {
	if sm == nil {
		return 0
	}
	var n int
	if err := sm.db.QueryRowxContext(ctx,
		`SELECT COUNT(*) FROM admin_sessions WHERE expires_at > ?`,
		formatSessionTime(nowSessionTime())).Scan(&n); err != nil {
		return 0
	}
	return n
}

// nullString trims oversize text fields before INSERT so a hostile 10 MB
// User-Agent cannot bloat admin_sessions. Empty strings stay empty (column
// is nullable; COALESCE on read normalizes).
func nullString(s string) any {
	const maxLen = 512
	s = strings.TrimSpace(s)
	if len(s) > maxLen {
		s = s[:maxLen]
	}
	if s == "" {
		return nil
	}
	return s
}
