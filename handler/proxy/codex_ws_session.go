package proxyhandler

import (
	"container/list"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/deliciousbuding/metapi-go/config"
)

const (
	codexSessionTTLMin  = 5 * time.Minute
	codexSessionMaxKeys = 10_000
)

type sessionResponseEntry struct {
	key         string
	responseID  string
	updatedAtMs int64
}

var (
	codexSessionResponseMu  sync.Mutex
	codexSessionRecency     list.List
	codexSessionResponseIDs = map[string]*list.Element{}
)

func codexSessionTTL() time.Duration {
	ttlMs := config.DefaultProxyStickySessionTtlMs
	if cfg := safeConfigGet(); cfg != nil && cfg.ProxyStickySessionTtlMs > 0 {
		ttlMs = cfg.ProxyStickySessionTtlMs
	}
	d := time.Duration(ttlMs) * time.Millisecond
	if d < codexSessionTTLMin {
		return codexSessionTTLMin
	}
	return d
}

func safeConfigGet() *config.Config {
	defer func() { _ = recover() }()
	return config.Get()
}

func normalizeCodexSessionKey(sessionID string) string {
	return strings.TrimSpace(sessionID)
}

// BuildCodexSessionResponseStoreKey scopes a WS client session to site/account/channel.
// Empty sessionID → empty key.
func BuildCodexSessionResponseStoreKey(sessionID string, siteID, accountID, channelID int64) string {
	sid := normalizeCodexSessionKey(sessionID)
	if sid == "" {
		return ""
	}
	parts := make([]string, 0, 4)
	if siteID > 0 {
		parts = append(parts, fmt.Sprintf("site:%d", siteID))
	}
	if accountID > 0 {
		parts = append(parts, fmt.Sprintf("account:%d", accountID))
	}
	if channelID > 0 {
		parts = append(parts, fmt.Sprintf("channel:%d", channelID))
	}
	parts = append(parts, "session:"+sid)
	return strings.Join(parts, "|")
}

func getCodexSessionResponseID(sessionID string) string {
	key := normalizeCodexSessionKey(sessionID)
	if key == "" {
		return ""
	}
	ttl := codexSessionTTL().Milliseconds()
	codexSessionResponseMu.Lock()
	defer codexSessionResponseMu.Unlock()
	elem := codexSessionResponseIDs[key]
	if elem == nil {
		return ""
	}
	now := time.Now().UnixMilli()
	entry := elem.Value.(*sessionResponseEntry)
	if entry.updatedAtMs+ttl <= now {
		removeCodexSessionLocked(elem)
		return ""
	}
	entry.updatedAtMs = now
	codexSessionRecency.MoveToFront(elem)
	return entry.responseID
}

func setCodexSessionResponseID(sessionID, responseID string) {
	key := normalizeCodexSessionKey(sessionID)
	rid := strings.TrimSpace(responseID)
	if key == "" || rid == "" {
		return
	}
	ttl := codexSessionTTL().Milliseconds()
	codexSessionResponseMu.Lock()
	defer codexSessionResponseMu.Unlock()
	now := time.Now().UnixMilli()
	if elem := codexSessionResponseIDs[key]; elem != nil {
		entry := elem.Value.(*sessionResponseEntry)
		entry.responseID, entry.updatedAtMs = rid, now
		codexSessionRecency.MoveToFront(elem)
		return
	}
	// Reads and writes both refresh the TTL. Only visit the expired suffix
	// and, if still at capacity, the least recently used live entry.
	for oldest := codexSessionRecency.Back(); oldest != nil; oldest = codexSessionRecency.Back() {
		if len(codexSessionResponseIDs) < codexSessionMaxKeys && oldest.Value.(*sessionResponseEntry).updatedAtMs+ttl > now {
			break
		}
		removeCodexSessionLocked(oldest)
	}
	codexSessionResponseIDs[key] = codexSessionRecency.PushFront(&sessionResponseEntry{key: key, responseID: rid, updatedAtMs: now})
}

func removeCodexSessionLocked(elem *list.Element) {
	delete(codexSessionResponseIDs, elem.Value.(*sessionResponseEntry).key)
	codexSessionRecency.Remove(elem)
}

func clearCodexSessionResponseID(sessionID string) {
	key := normalizeCodexSessionKey(sessionID)
	codexSessionResponseMu.Lock()
	defer codexSessionResponseMu.Unlock()
	if elem := codexSessionResponseIDs[key]; elem != nil {
		removeCodexSessionLocked(elem)
	}
}

// ResetCodexSessionResponseStoreForTest clears process-local state (tests only).
func ResetCodexSessionResponseStoreForTest() {
	codexSessionResponseMu.Lock()
	defer codexSessionResponseMu.Unlock()
	clear(codexSessionResponseIDs)
	codexSessionRecency.Init()
}

// ---- socket session store ----

type codexWSSocketSession struct {
	sessionID string
	conn      *websocket.Conn
	socketURL string
	mu        sync.Mutex // serialise turns on one session
	lastUsed  time.Time
}

var (
	codexWSSocketMu       sync.Mutex
	codexWSSocketSessions = map[string]*codexWSSocketSession{}
)

func getOrCreateCodexWSSocketSession(sessionID string) *codexWSSocketSession {
	key := normalizeCodexSessionKey(sessionID)
	codexWSSocketMu.Lock()
	defer codexWSSocketMu.Unlock()
	if s, ok := codexWSSocketSessions[key]; ok {
		return s
	}
	if len(codexWSSocketSessions) >= codexSessionMaxKeys {
		return nil
	}
	s := &codexWSSocketSession{sessionID: key}
	codexWSSocketSessions[key] = s
	return s
}

func takeCodexWSSocketSession(sessionID string) *codexWSSocketSession {
	key := normalizeCodexSessionKey(sessionID)
	codexWSSocketMu.Lock()
	defer codexWSSocketMu.Unlock()
	s := codexWSSocketSessions[key]
	delete(codexWSSocketSessions, key)
	return s
}

func clearSessionSocket(session *codexWSSocketSession, conn *websocket.Conn) {
	if session == nil {
		return
	}
	if session.conn == conn {
		session.conn = nil
		session.socketURL = ""
	}
}

// CloseCodexWebsocketSession closes the upstream socket for a session key.
// Intentionally preserves remembered previous_response_id (TS parity).
func CloseCodexWebsocketSession(sessionID string) {
	s := takeCodexWSSocketSession(sessionID)
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn != nil {
		_ = s.conn.Close(websocket.StatusNormalClosure, "session close")
		s.conn = nil
		s.socketURL = ""
	}
}
