package upstream

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/service/channelplugins"
	"github.com/deliciousbuding/metapi-go/store"
	"github.com/jmoiron/sqlx"
)

const connectDiscoveryMaxModels = 10000

func connectDiscoveryError(message string) error {
	return &Error{Status: http.StatusBadGateway, Message: message}
}

func normalizeConnectModels(names []string) ([]string, error) {
	if len(names) > connectDiscoveryMaxModels {
		return nil, connectDiscoveryError("Upstream model catalog exceeds the 10000 model limit")
	}
	models := make([]string, 0, len(names))
	seen := map[string]bool{}
	for _, name := range names {
		name = strings.TrimSpace(name)
		if !validName(name) || !routing.IsExactRouteModelPattern(name) {
			return nil, connectDiscoveryError("Upstream model catalog contains an invalid model name")
		}
		if !seen[name] {
			seen[name] = true
			models = append(models, name)
		}
	}
	slices.Sort(models)
	return models, nil
}

func presetConnectModels(names []string) ([]string, Discovery, error) {
	models, err := normalizeConnectModels(names)
	if err != nil {
		return nil, Discovery{}, err
	}
	if len(models) == 0 {
		return models, Discovery{Status: "empty", Message: "No models discovered; add models to finish configuration"}, nil
	}
	return models, Discovery{Status: "preset", Message: "Using preset models; upstream model availability was not verified"}, nil
}

func discoverConnectModels(ctx context.Context, db *sqlx.DB, in ConnectInput) ([]string, Discovery, error) {
	if in.CredentialKind == store.DirectCredentialGCPServiceAccount {
		if _, err := modelCatalogCustomHeaders(in.Channel.CustomHeaders); err != nil {
			return nil, Discovery{}, err
		}
		// A new service account has durable material but no cached token.
		// Preserve lazy exchange: stored requests and catalog refresh resolve
		// it through the credential owner after this connection is created.
		models, discovery, err := presetConnectModels(in.RecommendedModels)
		if err == nil {
			discovery.Message = "Upstream model availability was not verified; refresh models after creating the connection to resolve the GCP service account credential"
		}
		return models, discovery, err
	}
	if binding := in.Channel.RequestConfig.Provider; binding != nil && binding.Catalog != nil {
		if err := in.Channel.RequestConfig.ValidateEndpoints(in.Channel.Endpoints); err != nil {
			return nil, Discovery{}, err
		}
		read := func(context.Context, []string) (catalogCredential, error) {
			return catalogCredential{in.CredentialKind, in.Secret}, nil
		}
		models, discovery, _, err := discoverProviderCatalog(ctx, channelplugins.New(db), *binding, in.Channel.ChannelProxy, in.Channel.CustomHeaders, in.Channel.UseSystemProxy, read, nil)
		return models, discovery, err
	}
	models, discovery, err := discoverUpstreamCatalog(ctx, in.Channel.Endpoints, func(context.Context) (string, error) {
		return in.Secret, nil
	}, in.Channel.ChannelProxy, in.Channel.CustomHeaders, in.Channel.UseSystemProxy)
	// Connect keeps the first-run UX fallbacks: no derivable catalog endpoint,
	// an endpoint that does not serve a catalog, or an authoritative empty
	// catalog all fall back to the preset list. Refresh (refresh_catalog.go)
	// uses the fallback-free core so an empty/missing catalog is an honest
	// answer, not a silently preserved preset.
	if errors.Is(err, errNoCatalogEndpoint) || errors.Is(err, errCatalogUnserved) || (err == nil && len(models) == 0) {
		return presetConnectModels(in.RecommendedModels)
	}
	return models, discovery, err
}
