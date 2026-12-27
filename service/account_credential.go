package service

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/store"
)

const (
	credentialVersion = "v1"
)

// buildCredentialKey derives a 32-byte AES key from config.AccountCredentialSecret.
// Uses SHA-256 of the explicitly set ACCOUNT_CREDENTIAL_SECRET env var.
// If not configured, falls back to a hardcoded default with a startup warning
// (config.Validate() already logs this as UNSAFE).
func buildCredentialKey(cfg *config.Config) []byte {
	secret := strings.TrimSpace(cfg.AccountCredentialSecret)
	if secret == "" {
		secret = "metapi-go-default-credential-key-change-me" // standalone default, not chained to AUTH_TOKEN
	}
	h := sha256.Sum256([]byte(secret))
	return h[:]
}

// EncryptAccountPassword encrypts a password with AES-256-GCM.
// Returns "v1:base64url(iv):base64url(tag):base64url(ciphertext)".
// Mirrors TS encryptAccountPassword().
func EncryptAccountPassword(cfg *config.Config, password string) (string, error) {
	key := buildCredentialKey(cfg)
	iv := make([]byte, 12)
	if _, err := io.ReadFull(rand.Reader, iv); err != nil {
		return "", fmt.Errorf("crypto/rand failed: %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("aes.NewCipher failed: %w", err)
	}

	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("cipher.NewGCM failed: %w", err)
	}

	ciphertext := aesgcm.Seal(nil, iv, []byte(password), nil)
	// GCM appends the 16-byte auth tag at the end of ciphertext.
	tagStart := len(ciphertext) - 16
	encrypted := ciphertext[:tagStart]
	tag := ciphertext[tagStart:]

	return credentialVersion + ":" +
		base64URLEncode(iv) + ":" +
		base64URLEncode(tag) + ":" +
		base64URLEncode(encrypted), nil
}

// DecryptAccountPassword decrypts a ciphertext produced by EncryptAccountPassword.
// Returns empty string on any failure (mirrors TS: returns null/error silently).
func DecryptAccountPassword(cfg *config.Config, cipherText string) string {
	parts := strings.SplitN(cipherText, ":", 4)
	if len(parts) != 4 || parts[0] != credentialVersion {
		return ""
	}

	key := buildCredentialKey(cfg)
	iv, err := base64URLDecode(parts[1])
	if err != nil || len(iv) != 12 {
		return ""
	}
	tag, err := base64URLDecode(parts[2])
	if err != nil || len(tag) != 16 {
		return ""
	}
	encrypted, err := base64URLDecode(parts[3])
	if err != nil {
		return ""
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return ""
	}

	aesgcm, err := cipher.NewGCM(block)
	if err != nil {
		return ""
	}

	// Recombine ciphertext + tag for GCM
	ciphertext := append(encrypted, tag...)
	plain, err := aesgcm.Open(nil, iv, ciphertext, nil)
	if err != nil {
		return ""
	}
	return string(plain)
}

// base64URLEncode encodes bytes to base64url without padding.
func base64URLEncode(data []byte) string {
	return base64.RawURLEncoding.EncodeToString(data)
}

// base64URLDecode decodes base64url without padding.
func base64URLDecode(s string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(s)
}

// AccountCredentialMode is the credential mode for an account.
type AccountCredentialMode string

const (
	CredentialModeAuto    AccountCredentialMode = "auto"
	CredentialModeSession AccountCredentialMode = "session"
	CredentialModeAPIKey  AccountCredentialMode = "apikey"
)

// AccountCapabilities describes what an account can do.
type AccountCapabilities struct {
	CanCheckin        bool `json:"canCheckin"`
	CanRefreshBalance bool `json:"canRefreshBalance"`
	ProxyOnly         bool `json:"proxyOnly"`
}

// ---- Credential mode resolution ----

// GetCredentialModeFromExtraConfig reads credentialMode from extraConfig JSON.
func GetCredentialModeFromExtraConfig(extraConfig *string) AccountCredentialMode {
	config := ParseExtraConfig(extraConfig)
	if config == nil {
		return ""
	}
	if mode, ok := config["credentialMode"].(string); ok {
		normalized := NormalizeCredentialMode(mode)
		if normalized != "" {
			return normalized
		}
	}
	return ""
}

// NormalizeCredentialMode normalizes a credential mode string.
func NormalizeCredentialMode(input string) AccountCredentialMode {
	normalized := AccountCredentialMode(strings.TrimSpace(strings.ToLower(input)))
	switch normalized {
	case CredentialModeAuto, CredentialModeSession, CredentialModeAPIKey:
		return normalized
	}
	return ""
}

// ResolveStoredCredentialMode resolves the effective credential mode from storage.
// 1. Read extraConfig.credentialMode; if explicit and != "auto", return it
// 2. Treat legacy mirrored accessToken/apiToken rows as "apikey"
// 3. If accessToken is non-empty, return "session"
// 4. Otherwise return "apikey"
func ResolveStoredCredentialMode(account *store.Account) AccountCredentialMode {
	fromConfig := GetCredentialModeFromExtraConfig(account.ExtraConfig)
	if fromConfig != "" && fromConfig != CredentialModeAuto {
		return fromConfig
	}
	if hasMirroredAPIKeyToken(account) {
		return CredentialModeAPIKey
	}
	if HasSessionToken(account.AccessToken) {
		return CredentialModeSession
	}
	return CredentialModeAPIKey
}

// ResolveRequestedCredentialMode resolves the requested credential mode from input.
func ResolveRequestedCredentialMode(input *string) AccountCredentialMode {
	if input == nil {
		return CredentialModeAuto
	}
	mode := NormalizeCredentialMode(*input)
	if mode == "" {
		return CredentialModeAuto
	}
	return mode
}

// HasSessionToken checks whether the account has a valid session token value.
func HasSessionToken(accessToken string) bool {
	return strings.TrimSpace(accessToken) != ""
}

// IsAPIKeyConnection checks if an account is an API key connection.
func IsAPIKeyConnection(account *store.Account) bool {
	return ResolveStoredCredentialMode(account) == CredentialModeAPIKey
}

func hasMirroredAPIKeyToken(account *store.Account) bool {
	if account == nil || account.APIToken == nil {
		return false
	}
	accessToken := strings.TrimSpace(account.AccessToken)
	apiToken := strings.TrimSpace(*account.APIToken)
	return accessToken != "" && apiToken != "" && accessToken == apiToken
}

// BuildCapabilitiesForAccount returns the capabilities for an account.
func BuildCapabilitiesForAccount(account *store.Account) AccountCapabilities {
	mode := ResolveStoredCredentialMode(account)
	hasToken := HasSessionToken(account.AccessToken)
	return BuildCapabilitiesFromCredentialMode(mode, hasToken)
}

// OfficialBalanceProvider selects a vendor balance endpoint only for API key
// accounts. Do not substitute a session or an OAuth token for a vendor key.
func OfficialBalanceProvider(account *store.Account, platformName, baseURL string) (platform.OfficialBalanceProvider, error) {
	provider := platform.ResolveOfficialBalanceProvider(platformName, baseURL)
	if provider == nil || !IsAPIKeyConnection(account) || (account.OAuthProvider != nil && strings.TrimSpace(*account.OAuthProvider) != "") {
		return nil, nil
	}
	extra := ParseExtraConfig(account.ExtraConfig)
	if extra == nil && account.ExtraConfig != nil && strings.TrimSpace(*account.ExtraConfig) != "" {
		return nil, fmt.Errorf("invalid account configuration for official balance")
	}
	if extra["oauth"] != nil {
		return nil, nil
	}
	if account.APIToken == nil || strings.TrimSpace(*account.APIToken) == "" || IsMaskedTokenValue(*account.APIToken) {
		return nil, fmt.Errorf("missing or masked balance API key")
	}
	return provider, nil
}

// SiteAccountCapabilities includes provider operations available without
// dashboard access. Balance support alone never enables check-in.
func SiteAccountCapabilities(account *store.Account, platformName, baseURL string) AccountCapabilities {
	caps := BuildCapabilitiesForAccount(account)
	if caps.ProxyOnly {
		if provider, err := OfficialBalanceProvider(account, platformName, baseURL); err == nil && provider != nil {
			caps.CanRefreshBalance, caps.ProxyOnly = true, false
		}
	}
	return caps
}

// BuildCapabilitiesFromCredentialMode returns capabilities from credential mode.
func BuildCapabilitiesFromCredentialMode(mode AccountCredentialMode, hasSessionToken bool) AccountCapabilities {
	sessionCapable := mode != CredentialModeAPIKey && hasSessionToken
	return AccountCapabilities{
		CanCheckin:        sessionCapable,
		CanRefreshBalance: sessionCapable,
		ProxyOnly:         !sessionCapable,
	}
}

// EncryptPassword encrypts a password for storage in extraConfig.autoRelogin.passwordCipher.
func EncryptPassword(cfg *config.Config, password string) (string, error) {
	return EncryptAccountPassword(cfg, password)
}

// DecryptPassword decrypts a password from extraConfig.
func DecryptPassword(cfg *config.Config, cipherText string) string {
	return DecryptAccountPassword(cfg, cipherText)
}
