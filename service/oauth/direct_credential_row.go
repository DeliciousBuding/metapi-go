package oauth

import (
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/gcpsa"
	"github.com/deliciousbuding/metapi-go/store"
)

type directCredentialRow struct {
	ChannelID      int64                  `db:"channel_id"`
	ChannelOrigin  string                 `db:"channel_origin"`
	ChannelSource  int64                  `db:"channel_source"`
	Origin         string                 `db:"origin_key"`
	SourceID       int64                  `db:"source_id"`
	Secret         string                 `db:"secret"`
	Kind           string                 `db:"kind"`
	RawOAuth       string                 `db:"oauth_state"`
	GCPMaterial    *string                `db:"gcp_service_account"`
	Provider       string                 `db:"provider"`
	Enabled        bool                   `db:"enabled"`
	ChannelEnabled bool                   `db:"channel_enabled"`
	State          store.DirectOAuthState `db:"-"`
	RawEndpoints   string                 `db:"endpoint_config"`
	Endpoints      store.DirectEndpoints  `db:"-"`
}

func directOAuthProvider(provider string) string {
	switch provider {
	case "codex", "fenno":
		return string(ProviderCodex)
	case "claudecode":
		return string(ProviderClaude)
	case "antigravity":
		return string(ProviderAntigravity)
	case "github_copilot":
		return string(ProviderCopilot)
	case "xai_subscription":
		return string(ProviderGrok)
	default:
		return ""
	}
}

func (row *directCredentialRow) validate() error {
	if !row.Enabled || !row.ChannelEnabled {
		return ErrDirectCredentialUnavailable
	}
	if row.Endpoints.Scan(row.RawEndpoints) != nil {
		return ErrDirectCredentialUnavailable
	}
	if row.Kind == store.DirectCredentialNone {
		if !store.DirectProviderAllowsAnonymous(row.Provider) || row.Endpoints.AnonymousProtocolMask() == 0 || row.Secret != "" || row.State.Scan(row.RawOAuth) != nil || row.State != (store.DirectOAuthState{}) {
			return ErrDirectCredentialUnavailable
		}
		return nil
	}
	if row.Kind == store.DirectCredentialGCPServiceAccount {
		// The live token cache may be empty until the first exchange; the
		// material is what makes the credential resolvable.
		if row.GCPMaterial == nil {
			return ErrDirectCredentialUnavailable
		}
		if _, _, err := gcpsa.Parse(*row.GCPMaterial); err != nil {
			return ErrDirectCredentialUnavailable
		}
		if row.State.Scan(row.RawOAuth) != nil {
			return ErrDirectCredentialUnavailable
		}
		return nil
	}
	if row.Kind != store.DirectCredentialAPIKey && row.Kind != store.DirectCredentialOAuth {
		return ErrDirectCredentialUnavailable
	}
	if row.Provider == "antigravity" && row.Kind != store.DirectCredentialOAuth {
		return ErrDirectCredentialUnavailable
	}
	if row.Kind == store.DirectCredentialOAuth {
		if directOAuthProvider(row.Provider) == "" || row.State.Scan(row.RawOAuth) != nil {
			return ErrDirectCredentialUnavailable
		}
		// Copilot stores the durable GitHub token only in oauth_state; the
		// short-lived Copilot token is exchanged lazily into secret.
		if strings.TrimSpace(row.Secret) == "" && directOAuthProvider(row.Provider) != string(ProviderCopilot) &&
			directOAuthProvider(row.Provider) != string(ProviderAntigravity) {
			return ErrDirectCredentialUnavailable
		}
		if row.Provider == "antigravity" {
			if _, err := ParseAntigravityImportMaterial(row.State.RefreshToken + "|" + row.State.ProjectID); err != nil || row.State.ClientID != antigravityClientID {
				return ErrDirectCredentialUnavailable
			}
		}
	} else if strings.TrimSpace(row.Secret) == "" {
		return ErrDirectCredentialUnavailable
	}
	return nil
}

func directCredentialResult(row *directCredentialRow) *DirectCredentialResult {
	accountID := row.State.AccountID
	if accountID == "" && directOAuthProvider(row.Provider) == string(ProviderCodex) {
		if identity := ParseCodexAccessToken(row.Secret); identity != nil {
			accountID = identity.ChatGPTAccountID
		}
	}
	return &DirectCredentialResult{AccessToken: row.Secret, Kind: row.Kind, Provider: row.Provider, AccountID: accountID, ProjectID: row.State.ProjectID}
}
