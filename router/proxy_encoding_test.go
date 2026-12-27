package router

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/web"
)

func TestCompressedJSONRouterLimitsAndAdmission(t *testing.T) {
	const limit = 256
	t.Setenv("METAPI_ENABLE_PROXY_STUB", "1")
	old, rt := config.GetSafe(), config.RuntimeSafe()
	config.Set(&config.Config{ProxyMaxChannelAttempts: 1})
	config.SetRuntime(&config.RuntimeSettings{})
	auth.ResetKeyAdmissionForTest()
	t.Cleanup(func() {
		config.Set(old)
		config.SetRuntime(rt)
		auth.ResetKeyAdmissionForTest()
	})
	db := sqlitetest.Open(t)
	if _, err := db.Exec(`INSERT INTO downstream_api_keys(name,key,supported_models,max_tpm,access_policy) VALUES
		('plain','plain','["*"]',NULL,NULL),
		('tpm','tpm','["*"]',64,NULL),
		('quota','quota','["*"]',NULL,'{"quota":{"totalTokens":64,"period":{"type":"all_time"}}}')`); err != nil {
		t.Fatal(err)
	}
	h := New(db, &config.Config{RequestBodyLimit: limit, FileUploadLimitBytes: 2 * limit}, web.Dist)

	zip := func(data []byte, extra int) []byte {
		t.Helper()
		var buf bytes.Buffer
		z := gzip.NewWriter(&buf)
		z.Extra = make([]byte, extra)
		if _, err := z.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return buf.Bytes()
	}
	raw := []byte(`{"model":"fixture","input":"x","max_output_tokens":64}`)
	padded := append(bytes.Clone(raw), bytes.Repeat([]byte(" "), limit-len(raw))...)
	extra := limit - len(zip(raw, 0))
	exact, over := zip(raw, extra), zip(raw, extra+1)
	if len(exact) != limit || len(over) != limit+1 {
		t.Fatal("incorrect compressed boundary fixture")
	}
	compressed := zip(raw, 0)
	expanded := zip(append(padded, ' '), 0)
	for _, tc := range []struct {
		name, path, token, encoding string
		body                        []byte
		chunked                     bool
		want                        int
		code                        string
	}{
		{"wire exact", "/v1/responses", "plain", "gzip", exact, true, 200, ""},
		{"wire over", "/v1/responses", "plain", "gzip", over, false, 413, ""},
		{"chunked wire over", "/v1/responses", "plain", "gzip", over, true, 413, "request_too_large"},
		{"decoded exact", "/responses/compact", "plain", "gzip", zip(padded, 0), true, 200, ""},
		{"decoded over", "/v1beta/models/fixture:generateContent", "plain", "gzip", expanded, false, 413, "request_too_large"},
		{"image limit", "/v1/images/generations", "plain", "gzip", expanded, false, 200, ""},
		{"intermediate over", "/chat/completions", "plain", "gzip, gzip", zip(over, 0), false, 413, "request_too_large"},
		{"depth", "/v1/chat/completions", "plain", "gzip,gzip,gzip,gzip,gzip", compressed, false, 413, "request_too_large"},
		{"unsupported", "/responses", "plain", "unknown,gzip", []byte("bad"), false, 415, "unsupported_content_encoding"},
		{"identity", "/responses", "plain", "identity", raw, false, 200, ""},
		{"TPM", "/v1/responses", "tpm", "gzip", compressed, false, 429, "over_tpm"},
		{"quota", "/responses", "quota", "gzip", compressed, true, 429, "insufficient_quota"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tc.path, bytes.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Content-Encoding", tc.encoding)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			if tc.chunked {
				req.ContentLength = -1
				req.TransferEncoding = []string{"chunked"}
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("got %d, want %d: %s", w.Code, tc.want, w.Body)
			}
			if tc.want != 200 {
				var got struct{ Error struct{ Code, Type string } }
				if json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Error.Code != tc.code ||
					(tc.want != 429 && got.Error.Type != "invalid_request_error") {
					t.Errorf("unexpected error: %s", w.Body)
				}
			} else if !strings.Contains(w.Body.String(), "fixture") {
				t.Errorf("missing model: %s", w.Body)
			}
		})
	}
	var used, held int
	if err := db.Get(&used, "SELECT SUM(used_requests) FROM downstream_api_keys"); err != nil || used != 4 {
		t.Fatalf("used=%d want 4: %v", used, err)
	}
	if err := db.Get(&held, "SELECT COUNT(*) FROM downstream_quota_reservations"); err != nil || held != 0 {
		t.Fatalf("pending reservations=%d: %v", held, err)
	}
}
