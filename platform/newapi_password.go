package platform

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net/http"
	"strings"
)

// AnyRouter advertises New API's password policy before login. Treat only a
// missing legacy route or an explicit disabled flag as plaintext-capable.
func newAPIPasswordKey(ctx context.Context, baseURL string, proxy *ProxyConfig) (map[string]any, error) {
	answer, err := fetchNewAPIV1SessionJSON(ctx, baseURL+"/api/user/login/encryption-key", http.MethodGet, nil, map[string]string{"X-Requested-With": "XMLHttpRequest"}, proxy)
	if answer.Status == http.StatusNotFound || answer.Status == http.StatusMethodNotAllowed {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data := successfulData(answer.Parsed)
	enabled, ok := getBool(data, "enabled")
	if !ok {
		return nil, errors.New("invalid password encryption policy")
	}
	if !enabled {
		return nil, nil
	}
	return data, nil
}

func addNewAPIPassword(body map[string]any, password string, key map[string]any) error {
	if key == nil {
		body["password"] = password
		return nil
	}
	kid, _ := getString(key, "kid")
	pemKey, _ := getString(key, "public_key")
	block, _ := pem.Decode([]byte(pemKey))
	if block == nil || strings.TrimSpace(kid) == "" {
		return errors.New("invalid password encryption key")
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	public, ok := parsed.(*rsa.PublicKey)
	if err != nil || !ok || public.N.BitLen() < 2048 {
		return errors.New("unsupported password encryption key")
	}
	encrypted, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, public, []byte(password), nil)
	if err != nil {
		return errors.New("could not encrypt password")
	}
	body["password_encrypted"] = base64.StdEncoding.EncodeToString(encrypted)
	body["encryption_key_id"] = kid
	return nil
}

func (n *NewApiAdapter) passwordLogin(ctx context.Context, baseURL, username, password string, proxy *ProxyConfig) (loginResponse, error) {
	if n.PlatformName() != "anyrouter" {
		return fetchLoginResponse(ctx, baseURL, username, password, proxy)
	}
	key, err := newAPIPasswordKey(ctx, baseURL, proxy)
	if err != nil {
		return loginResponse{}, errors.New("could not verify AnyRouter password policy; " + newAPIManualPATImport)
	}
	body := map[string]any{"username": username}
	if err := addNewAPIPassword(body, password, key); err != nil {
		return loginResponse{}, err
	}
	return fetchLoginSessionResponse(ctx, baseURL+"/api/user/login", http.MethodPost, body, map[string]string{"X-Requested-With": "XMLHttpRequest"}, proxy)
}
