package proxyhandler

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/routing"
)

// Called only for upstream 2xx, before response headers or success accounting.
// A failed durable write is terminal: retrying a POST could create duplicates.
func processVideoTaskResponse(ctx *Ctx, selected *routing.SelectedChannel, method, path string, body []byte) ([]byte, error) {
	if ctx == nil || selected == nil || selected.Direct == nil {
		return maybeRewriteVideosCreateResponse(ctx, selected, path, body), nil
	}
	if !strings.HasPrefix(path, "/v1/videos") {
		return body, nil
	}
	if method == http.MethodGet && isDirectVideoContentPath(path) {
		return body, nil
	}
	if method == http.MethodDelete && ctx.videoTask != nil {
		if ctx.db == nil {
			return nil, errors.New("video task storage is unavailable")
		}
		ctx.videoUsageVerified = true
		if len(body) == 0 {
			return body, nil
		}
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return nil, errors.New("invalid upstream video response")
	}
	if method == http.MethodPost {
		var upstreamID string
		_ = json.Unmarshal(payload["id"], &upstreamID)
		if !validVideoUpstreamID(upstreamID) {
			return nil, errors.New("upstream video response has no valid task ID")
		}
		publicID := directVideoIDPrefix + strings.TrimPrefix(newPublicVideoID(), "video_")
		taskIdentity := videoIdentity(ctx, selected.Direct)
		if ctx.videoTask != nil {
			taskIdentity.SourcePublicID = ctx.videoTask.PublicID
		}
		identity, err := json.Marshal(taskIdentity)
		if err != nil {
			return nil, errors.New("video task identity cannot be encoded")
		}
		db := ctx.db
		if db == nil {
			return nil, errors.New("video task storage is unavailable")
		}
		now := videoTaskNow().UTC().Format(time.RFC3339)
		if capture := ctx.videoCapture; capture != nil {
			if capture.db != db || capture.identity != string(identity) {
				return nil, errors.New("video task capture does not match the response")
			}
			publicID = capture.publicID
			result, updateErr := db.Exec(`UPDATE proxy_video_tasks SET upstream_video_id=?,created_at=?,updated_at=? WHERE public_id=? AND upstream_video_id='' AND direct_identity=? AND requested_model=? AND actual_model=?`, upstreamID, now, now, publicID, capture.identity, ctx.RequestedModel, selected.ActualModel)
			err = updateErr
			if err == nil {
				n, rowsErr := result.RowsAffected()
				if rowsErr != nil || n != 1 {
					err = errors.New("video task capture is unavailable")
				}
			}
		} else {
			_, err = db.Exec(`INSERT INTO proxy_video_tasks (public_id, upstream_video_id, site_url, token_value,
				requested_model, actual_model, channel_id, direct_identity, accounting_state, created_at, updated_at)
				VALUES (?, ?, '', '', ?, ?, ?, ?, '{"version":1}', ?, ?)`, publicID, upstreamID, ctx.RequestedModel, selected.ActualModel,
				-selected.Direct.ItemID, string(identity), now, now)
		}
		if err != nil {
			return nil, errors.New("video task could not be persisted")
		}
		ctx.videoAccountingTask = &directVideoTask{PublicID: publicID, UpstreamID: upstreamID, RequestedModel: ctx.RequestedModel, ActualModel: selected.ActualModel, Identity: taskIdentity}
		ctx.videoUsageVerified = true
		payload["id"], _ = json.Marshal(publicID)
		if ctx.videoTask != nil {
			if _, ok := payload["remixed_from_video_id"]; ok {
				payload["remixed_from_video_id"], _ = json.Marshal(ctx.videoTask.PublicID)
			}
		}
	} else if ctx.videoTask != nil {
		var returnedID string
		_ = json.Unmarshal(payload["id"], &returnedID)
		if method == http.MethodGet && returnedID != ctx.videoTask.UpstreamID {
			return nil, fmt.Errorf("upstream returned a different video task")
		}
		ctx.videoUsageVerified = true
		payload["id"], _ = json.Marshal(ctx.videoTask.PublicID)
		if _, ok := payload["remixed_from_video_id"]; ok {
			if ctx.videoTask.Identity.SourcePublicID != "" {
				payload["remixed_from_video_id"], _ = json.Marshal(ctx.videoTask.Identity.SourcePublicID)
			} else {
				payload["remixed_from_video_id"] = json.RawMessage("null")
			}
		}
	}
	return json.Marshal(payload)
}
