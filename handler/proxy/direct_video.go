package proxyhandler

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/channelplugin/contract"
	"github.com/deliciousbuding/metapi-go/proxy"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/go-chi/chi/v5"
)

const directVideoIDPrefix = "video_direct_"

func isDirectVideoContentPath(path string) bool {
	if !strings.HasPrefix(path, "/v1/videos/") {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(path, "/v1/videos/"), "/")
	return len(parts) == 2 && parts[0] != "" && parts[1] == "content"
}

type directVideoTask struct {
	PublicID, UpstreamID, RequestedModel, ActualModel string
	Identity                                          directVideoIdentity
}

var errDirectVideoUnavailable = errors.New("video task is unavailable for this client or route")

func loadDirectVideoTask(db *store.DB, publicID string) (*directVideoTask, error) {
	if db == nil {
		return nil, errors.New("video task storage is unavailable")
	}
	task := &directVideoTask{PublicID: publicID}
	var identity, created string
	err := db.QueryRow(`SELECT upstream_video_id, requested_model, actual_model, direct_identity, created_at
		FROM proxy_video_tasks WHERE public_id = ? AND direct_identity IS NOT NULL`, publicID).
		Scan(&task.UpstreamID, &task.RequestedModel, &task.ActualModel, &identity, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errDirectVideoUnavailable
	}
	if err != nil {
		return nil, errors.New("video task storage is unavailable")
	}
	if err := json.Unmarshal([]byte(identity), &task.Identity); err != nil ||
		(task.Identity.Version != 1 && task.Identity.Version != 2 && task.Identity.Version != 3) ||
		(task.Identity.Version == 3 && (!contract.ValidKey(task.Identity.DriverKey) || !contract.ValidFingerprint(task.Identity.DriverFingerprint) || !contract.ValidFingerprint(task.Identity.DriverBindingHash))) ||
		(task.Identity.Version != 3 && (task.Identity.DriverKey != "" || task.Identity.DriverFingerprint != "" || task.Identity.DriverBindingHash != "")) ||
		(task.Identity.Version == 1 && task.Identity.Protocol != 0) ||
		!store.ValidDirectProtocol(directVideoTaskProtocol(task.Identity)) || directVideoTaskProtocol(task.Identity)&store.DirectVideoProtocols == 0 ||
		task.Identity.Owner == "" || task.Identity.ItemID <= 0 || !validVideoUpstreamID(task.UpstreamID) {
		return nil, errDirectVideoUnavailable
	}
	createdAt, err := time.Parse(time.RFC3339, created)
	if err != nil || (videoTaskCacheTTL() > 0 && videoTaskNow().UTC().Sub(createdAt) >= videoTaskCacheTTL()) {
		return nil, errDirectVideoUnavailable
	}
	return task, nil
}

// validVideoUpstreamID reports whether an upstream task id is safe to embed in
// a proxied path. Native providers use ids that are not restricted to the file
// id charset ("task/id ?#%" appears in provider fixtures), so the id is escaped
// with url.PathEscape when it enters the path; only path traversal segments and
// request-line controls remain forbidden.
func validVideoUpstreamID(id string) bool {
	return id != "" && !strings.ContainsAny(id, "\r\n\x00") && !proxy.ContainsPathTraversal(id)
}

func handleDirectVideoTask(w http.ResponseWriter, r *http.Request, suffix string) {
	pac := GetProxyAuth(r)
	if pac == nil {
		writeJSONError(w, http.StatusUnauthorized, "unauthorized", "invalid_request_error")
		return
	}
	publicID := chi.URLParam(r, "id")
	if !validProxiedResourceID(publicID) {
		writeJSONError(w, http.StatusBadRequest, "invalid video id", "invalid_request_error")
		return
	}
	task, err := loadDirectVideoTask(proxyScopeFromContext(r.Context()).db, publicID)
	if err != nil || task.Identity.Owner != directVideoOwner(pac) {
		status := http.StatusNotFound
		if err != nil && !errors.Is(err, errDirectVideoUnavailable) {
			status = http.StatusServiceUnavailable
		}
		writeJSONError(w, status, errDirectVideoUnavailable.Error(), "invalid_request_error")
		return
	}
	if suffix == "/content" && directVideoTaskProtocol(task.Identity) != store.DirectProtocolVideo &&
		!validDirectNativeVideoContentVariant(r.URL.Query().Get("variant")) {
		writeJSONError(w, http.StatusBadRequest, "unsupported native video content variant", "invalid_request_error")
		return
	}
	ctx, result := PrepareCtx(r, SurfConfig{Endpoint: "videos", DownstreamPath: "/v1/videos/" + url.PathEscape(task.UpstreamID) + suffix,
		DefaultModel: task.RequestedModel})
	if result != nil {
		writeJSONError(w, result.Status, result.Error, result.ErrorType)
		return
	}
	if ctx.RequestedModel != task.RequestedModel || ctx.IsStream {
		writeJSONError(w, http.StatusBadRequest, "video task model cannot change and streaming is unsupported", "invalid_request_error")
		return
	}
	ctx.videoTask = task
	channelID := -task.Identity.ItemID
	ctx.ForcedChannelID = &channelID
	dispatchUpstream(w, r, ctx)
}

// HandleVideosContent downloads content under the same task identity as polling.
func HandleVideosContent(w http.ResponseWriter, r *http.Request) {
	handleDirectVideoTask(w, r, "/content")
}

// HandleVideosRemix creates a separate owned task on the source task's grant.
func HandleVideosRemix(w http.ResponseWriter, r *http.Request) {
	handleDirectVideoTask(w, r, "/remix")
}
