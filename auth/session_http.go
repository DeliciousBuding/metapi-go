package auth

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/trustedproxy"
)

// SessionCookieName is the admin session cookie. HttpOnly + SameSite=Strict
// are always set; Secure follows CookieSecure().
const SessionCookieName = "metapi_session"

// CookieSecure resolves the Secure flag for the request. mode: "true" always,
// "false" never, anything else (default "auto") follows the request protocol
// so local plain-HTTP dev keeps working while HTTPS stays protected.
//
// An admitted same-host HTTPS Origin can only strengthen the cookie.
// It never changes client IP, proxy trust or URLs derived from the request.
func CookieSecure(r *http.Request, mode string) bool {
	switch mode {
	case "true":
		return true
	case "false":
		return false
	default: // "auto"
		return trustedproxy.IsHTTPS(r) || isHTTPSOrigin(r.Header.Get("Origin"), r)
	}
}

// SetSessionCookie writes the session cookie. Max-Age mirrors the sliding
// TTL; the browser drops the cookie around the same time the server expires
// the row (the server remains authoritative either way).
func SetSessionCookie(w http.ResponseWriter, r *http.Request, rawToken string, ttl time.Duration, secureMode string) {
	cookie := &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   int(ttl.Seconds()),
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   CookieSecure(r, secureMode),
	}
	http.SetCookie(w, cookie)
}

// RenewSessionCookie mirrors a server-confirmed slide. GET often has no
// Origin behind TLS termination. Never downgrade an existing Secure cookie
// when the public scheme cannot be determined. A plain HTTP browser may
// ignore that renewal; the original cookie remains valid until its deadline.
func RenewSessionCookie(w http.ResponseWriter, r *http.Request, ttl time.Duration, secureMode string) {
	raw := SessionCookieFromRequest(r)
	if raw == "" || ttl <= 0 {
		return
	}
	if secureMode != "false" && !CookieSecure(r, secureMode) &&
		trustedproxy.ForwardedProto(r) == "" && r.Header.Get("Origin") == "" {
		secureMode = "true"
	}
	noStore(w)
	SetSessionCookie(w, r, raw, ttl, secureMode)
}

// ClearSessionCookie expires the session cookie. Same Path/SameSite/Secure
// attributes as issuance or the browser ignores the deletion.
func ClearSessionCookie(w http.ResponseWriter, r *http.Request, secureMode string) {
	cookie := &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteStrictMode,
		Secure:   CookieSecure(r, secureMode),
	}
	http.SetCookie(w, cookie)
}

// SessionCookieFromRequest extracts the raw session credential from the
// request cookie, or "" when absent.
func SessionCookieFromRequest(r *http.Request) string {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(cookie.Value)
}

// ---------------------------------------------------------------------------
// Request-context identity for audit attribution.
// ---------------------------------------------------------------------------

type adminSessionIDKeyType struct{}

var adminSessionIDKey = adminSessionIDKeyType{}

// WithAdminSessionID records the session hash prefix on the request context
// so the audit middleware can attribute cookie-authenticated writes.
func WithAdminSessionID(ctx context.Context, sessionID string) context.Context {
	return context.WithValue(ctx, adminSessionIDKey, sessionID)
}

// GetAdminSessionID returns the session actor id ("" when the request used
// the Bearer track or no auth at all).
func GetAdminSessionID(ctx context.Context) string {
	v, _ := ctx.Value(adminSessionIDKey).(string)
	return v
}
