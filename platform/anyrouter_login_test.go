package platform

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAnyRouterEncryptedLoginAndProof(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	pub := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))
	var logins, proofs, logouts int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/user/login/encryption-key":
			fmt.Fprintf(w, `{"success":true,"data":{"enabled":true,"kid":"test","public_key":%q}}`, pub)
		case "POST /api/user/login", "POST /api/verify":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				return
			}
			enc, _ := body["password_encrypted"].(string)
			buf, err := base64.StdEncoding.DecodeString(enc)
			if err != nil {
				t.Error(err)
				return
			}
			password, err := rsa.DecryptOAEP(sha256.New(), rand.Reader, key, buf, nil)
			if _, plain := body["password"]; plain || body["encryption_key_id"] != "test" || err != nil || string(password) != "synthetic-password" {
				t.Error("incorrect password envelope")
				return
			}
			if r.URL.Path == "/api/user/login" {
				logins++
				http.SetCookie(w, &http.Cookie{Name: "new_api_refresh", Value: "fixture"})
				fmt.Fprint(w, `{"success":true,"data":{"user":{"id":42},"access_token":"short","session":{"sid":"fixture-sid"}}}`)
				return
			}
			proofs++
			fmt.Fprint(w, `{"success":true,"data":{"method":"password","scope":"access_token.generate","expires_at":4102444800,"proof_token":"proof"}}`)
		case "GET /api/user/access_tokens/catalog":
			fmt.Fprint(w, `{"success":true,"data":{"groups":[]}}`)
		case "POST /api/user/access_tokens":
			if r.Header.Get("X-Security-Proof") != "proof" {
				w.WriteHeader(403)
				fmt.Fprint(w, `{"success":false,"code":"SECURITY_PROOF_REQUIRED"}`)
				return
			}
			fmt.Fprint(w, `{"success":true,"data":{"token":"nap_durable"}}`)
		case "GET /api/verify/methods":
			fmt.Fprint(w, `{"success":true,"data":{"scope":"access_token.generate","methods":[{"method":"password","available":true}],"password_encryption_enabled":true}}`)
		case "POST /api/user/auth/logout":
			logouts++
			if r.Header.Get("Cookie") != "new_api_refresh=fixture" || r.Header.Get("X-Auth-Session") != "fixture-sid" || r.Header.Get("Authorization") != "Bearer short" {
				t.Error("logout did not use the temporary session")
			}
			fmt.Fprint(w, `{"success":true}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	got, err := GetAdapter("anyrouter").Login(t.Context(), srv.URL, "demo", "synthetic-password", nil, nil)
	if err != nil || !got.Success || got.AccessToken != "nap_durable" || got.PlatformUserID == nil || *got.PlatformUserID != 42 || logins != 1 || proofs != 1 || logouts != 1 {
		t.Fatalf("login %v, %v, calls %d/%d/%d", got.Message, err, logins, proofs, logouts)
	}
}

func TestAnyRouterInvalidPasswordPolicyStopsBeforeLogin(t *testing.T) {
	for _, body := range []string{`{}`, `{"success":true,"data":{"enabled":true,"kid":"broken","public_key":"not-a-key"}}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/api/user/login/encryption-key" {
				t.Error("credentials submitted despite invalid password policy")
			}
			fmt.Fprint(w, body)
		}))
		got, err := GetAdapter("anyrouter").Login(t.Context(), srv.URL, "demo", "synthetic-password", nil, nil)
		srv.Close()
		if err != nil || got.Success || got.AccessToken != "" {
			t.Fatalf("invalid policy accepted, err=%v", err)
		}
	}
}
