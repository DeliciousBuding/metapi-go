package proxyhandler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"testing/iotest"

	"github.com/andybalholm/brotli"
	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/klauspost/compress/zstd"
)

func encodeProxyJSON(t *testing.T, codec string, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	var writer io.WriteCloser
	switch codec {
	case "identity":
		return raw
	case "gzip", "x-gzip":
		return mustGzip(raw)
	case "deflate":
		return mustZlib(raw)
	case "br":
		writer = brotli.NewWriter(&buf)
	case "zstd":
		enc, err := zstd.NewWriter(&buf, zstd.WithEncoderConcurrency(1))
		if err != nil {
			t.Fatal(err)
		}
		writer = enc
	default:
		t.Fatalf("unexpected test codec %s", codec)
	}
	if _, err := writer.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCompressedJSONProxyProtocols(t *testing.T) {
	for i, codec := range []string{"gzip", "zstd", "br", "deflate"} {
		f := directWireFixtures[i]
		t.Run(f.provider+"/"+codec, func(t *testing.T) {
			var calls atomic.Int32
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				b, err := io.ReadAll(r.Body)
				if err != nil || !json.Valid(b) || !bytes.Contains(b, []byte("receipt-history")) ||
					len(r.Header.Values("Content-Encoding")) != 0 || r.ContentLength != int64(len(b)) {
					t.Errorf("upstream received encoding=%q length=%d body=%s err=%v", r.Header.Values("Content-Encoding"), r.ContentLength, b, err)
				}
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, f.response)
			}))
			defer upstream.Close()
			db := installAxonHubEndpointFixture(t, f.provider, upstream.URL, nil)
			id := insertWSAdmissionKey(t, db, "fixture-compressed", nil, 0, nil, 0)
			encoded := encodeProxyJSON(t, codec, []byte(f.request))
			// A caller can also mount the routes with auth already in context.
			f.request = string(encoded)
			out := callPlatformHTTP(t, f, false, http.Header{"Content-Encoding": {codec}})
			if out.Code != 200 || calls.Load() != 1 {
				t.Fatalf("standalone status=%d calls=%d body=%s", out.Code, calls.Load(), out.Body)
			}

			h := requestLifecycleMiddleware(db, auth.ProxyAuth(db)(directMediaRouter()), func(context.Context, store.GatewayRequest) error { return nil })
			send := func(b []byte, status int) {
				t.Helper()
				r := httptest.NewRequest("POST", f.path, bytes.NewReader(b))
				r.Header.Set("Authorization", "Bearer fixture-compressed")
				r.Header.Set("Content-Type", "Application/JSON; charset=utf-8")
				r.Header.Set("Content-Encoding", codec)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				if w.Code != status {
					t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
				}
				if status == 400 {
					var envelope struct{ Error struct{ Type, Code string } }
					if json.Unmarshal(w.Body.Bytes(), &envelope) != nil || envelope.Error.Type != "invalid_request_error" || envelope.Error.Code != "invalid_request_body" {
						t.Fatalf("unexpected error: %s", w.Body)
					}
				}
			}
			for _, bad := range [][]byte{nil, []byte("broken"), encoded[:len(encoded)-1], append(bytes.Clone(encoded), "junk"...), encodeProxyJSON(t, codec, []byte("{"))} {
				send(bad, 400)
			}
			if calls.Load() != 1 || readWSRequestCount(t, db, id) != 0 {
				t.Fatal("bad body reached upstream or consumed a request")
			}
			send(encoded, 200)
			if calls.Load() != 2 || readWSRequestCount(t, db, id) != 1 {
				t.Fatal("valid body was not admitted and dispatched exactly once")
			}
		})
	}
}

func TestCompressedJSONStackedUserBudget(t *testing.T) {
	db, users, user, keys := newBudgetProxyUser(t)
	videoExec(t, db, `UPDATE downstream_api_keys SET access_policy='{"quota":{"requests":1,"period":{"type":"all_time"}}}' WHERE key=?`, keys[0])
	if _, err := users.SetUserBudget(t.Context(), user.ID, 1, false); err != nil {
		t.Fatal(err)
	}
	h := requestLifecycleMiddleware(db, auth.ProxyAuth(db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var held, used int
		if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM downstream_quota_reservations WHERE key_id=k.id), k.used_requests
			FROM downstream_api_keys k WHERE k.key=?`, keys[0]).Scan(&held, &used); err != nil || held != 1 || used != 1 {
			t.Fatalf("admission held=%d used=%d: %v", held, used, err)
		}
		ctx, failure := PrepareCtx(r, SurfConfig{RequireModel: true, MaxRetries: 1})
		if failure != nil || ctx.RequestedModel != "fixture" || ctx.Body["max_completion_tokens"] != float64(4096) ||
			r.ContentLength != int64(len(ctx.RawBody)) || r.Header.Get("Content-Encoding") != "" ||
			r.Header.Get("Content-Length") != "" || r.GetBody != nil || len(r.TransferEncoding) != 0 {
			t.Fatalf("invalid budget rewrite, framing or model: failure=%+v", failure)
		}
		w.WriteHeader(204)
	})), func(context.Context, store.GatewayRequest) error { return nil })
	raw := []byte(`{"model":"fixture","messages":[{"role":"user","content":"分块"}]}`)
	wire := encodeProxyJSON(t, "zstd", encodeProxyJSON(t, "br", mustGzip(raw)))
	r := httptest.NewRequest("POST", "/chat/completions", iotest.OneByteReader(bytes.NewReader(wire)))
	r.Header.Set("Authorization", "Bearer "+keys[0])
	r.Header.Set("Content-Type", "application/json")
	r.Header.Add("Content-Encoding", " X-GZip , identity")
	r.Header.Add("Content-Encoding", "br, ZSTD")
	r.TransferEncoding = []string{"chunked"}
	r.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(wire)), nil }
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("user budget status=%d body=%s", w.Code, w.Body)
	}
}

func TestCompressedJSONPreflightAndRevalidation(t *testing.T) {
	db, _, user, keys := newBudgetProxyUser(t)
	videoExec(t, db, `UPDATE downstream_api_keys SET access_policy='{"quota":{"requests":1,"period":{"type":"all_time"}}}'`)
	h := requestLifecycleMiddleware(db, auth.ProxyAuth(db)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("unexpected admission")
	})), func(ctx context.Context, entry store.GatewayRequest) error {
		return store.InsertGatewayRequest(ctx, db, entry)
	})
	wire := mustGzip([]byte(`{"model":"fixture"}`))
	send := func(token string, body io.Reader, status int, code string) {
		t.Helper()
		req := httptest.NewRequest("POST", "/v1/chat/completions", body)
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Encoding", "gzip")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != status || !strings.Contains(rec.Body.String(), `"code":"`+code+`"`) {
			t.Fatalf("unexpected status=%d body=%s", rec.Code, rec.Body)
		}
	}
	unread := bytes.NewReader(wire)
	send("invalid-key", unread, 401, "invalid_api_key")
	if unread.Len() != len(wire) {
		t.Fatal("read the body before authentication")
	}
	send(keys[0], iotest.ErrReader(os.ErrDeadlineExceeded), 408, "request_body_timeout")
	for i, code := range []string{"key_disabled", "identity_changed"} {
		var keyID int64
		if err := db.Get(&keyID, "SELECT id FROM downstream_api_keys WHERE key=?", keys[i]); err != nil {
			t.Fatal(err)
		}
		body := io.MultiReader(bytes.NewReader(wire[:1]), onUpload(func() {
			var held int
			if err := db.Get(&held, "SELECT COUNT(*) FROM downstream_quota_reservations"); err != nil || held != 0 {
				t.Fatalf("preflight held %d reservations: %v", held, err)
			}
			if i == 0 {
				videoExec(t, db, "UPDATE downstream_api_keys SET enabled=FALSE WHERE key=?", keys[i])
			} else {
				videoExec(t, db, "UPDATE downstream_api_keys SET key_owner_type='system',owner_user_id=NULL WHERE key=?", keys[i])
			}
		}), bytes.NewReader(wire[1:]))
		send(keys[i], body, 403, code)
		var records []store.GatewayRequest
		if err := db.Select(&records, "SELECT * FROM gateway_requests WHERE reason_code=?", code); err != nil || len(records) != 1 {
			t.Fatalf("%s rejection records=%d: %v", code, len(records), err)
		}
		record := records[0]
		if record.TerminalStatus != "rejected_policy" || record.HTTPStatus == nil || *record.HTTPStatus != 403 || record.AttemptCount != 0 ||
			record.DownstreamAPIKeyID == nil || *record.DownstreamAPIKeyID != keyID ||
			record.OwnerUserID == nil || *record.OwnerUserID != user.ID || record.UserGroupID == nil || *record.UserGroupID != user.GroupID {
			t.Errorf("%s rejection lost original attribution: %+v", code, record)
		}
	}
	var used, held, usage int
	if err := db.QueryRow(`SELECT SUM(used_requests), (SELECT COUNT(*) FROM downstream_quota_reservations),
		(SELECT COUNT(*) FROM downstream_quota_usage) FROM downstream_api_keys`).Scan(&used, &held, &usage); err != nil || used != 0 || held != 0 || usage != 0 {
		t.Fatalf("rejected requests used=%d held=%d usage=%d: %v", used, held, usage, err)
	}
}

func TestCompressedJSONWindowAndMultipart(t *testing.T) {
	db := sqlitetest.Open(t)
	id := insertWSAdmissionKey(t, db, "upload-fixture", nil, 0, nil, 0)
	image := []byte{0, 0x1f, 0x8b, 0xff}
	h := auth.ProxyAuth(db)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, failure := PrepareCtx(r, SurfConfig{RequireModel: true})
		if failure != nil || !ctx.Multipart || ctx.RequestedModel != "client-alias" {
			t.Fatalf("expected multipart request: %+v", failure)
		}
		file, _, err := r.FormFile("input_reference")
		if err != nil {
			t.Fatal(err)
		}
		defer file.Close()
		if data, err := io.ReadAll(file); err != nil || !bytes.Equal(data, image) {
			t.Fatalf("image changed: %x, %v", data, err)
		}
		w.WriteHeader(204)
	}))
	send := func(contentType, encoding string, wire []byte, status int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/v1/images/edits", bytes.NewReader(wire))
		r.Header.Set("Authorization", "Bearer upload-fixture")
		r.Header.Set("Content-Type", contentType)
		r.Header.Set("Content-Encoding", encoding)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("got %d, want %d: %s", w.Code, status, w.Body)
		}
	}
	// A raw two-byte zstd block containing {} with a 16 MiB window.
	send("application/json", "zstd", []byte{0x28, 0xb5, 0x2f, 0xfd, 0, 0x70, 0x11, 0, 0, '{', '}'}, 413)
	body, contentType := providerUploadBody(t, image, "application/octet-stream")
	send(contentType, "unknown", body, 204)
	if readWSRequestCount(t, db, id) != 1 {
		t.Fatal("only the multipart upload should consume a request")
	}
}

type onUpload func()

func (f onUpload) Read([]byte) (int, error) {
	f()
	return 0, io.EOF
}
