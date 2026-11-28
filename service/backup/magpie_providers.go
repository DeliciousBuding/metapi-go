package backup

import (
	"fmt"
	"strings"

	"github.com/deliciousbuding/metapi-go/store"
)

type magpiePlanProvider struct {
	SourceID      int64
	ID            string
	Name          string
	Enabled       bool
	BaseURL       string
	Endpoints     store.DirectEndpoints
	Protocols     int
	Routing       string
	AccountModels map[string][]string
	UseProxy      bool
	ChannelProxy  string
	CustomHeader  string
	Credentials   []magpiePlanCredential
	Models        []string
}

// MagpieSkippedProvider names a provider this importer will not write. IDs and
// reasons are source identifiers only; names and URLs stay out of the preview.
type MagpieSkippedProvider struct {
	SourceID string   `json:"sourceId"`
	Type     string   `json:"type"`
	Reasons  []string `json:"reasons"`
}

func compileMagpieProvider(src MagpieSourceProvider, usedNames map[string]int, groupModels []string) (*magpiePlanProvider, []string, []string) {
	var reasons, residuals []string
	if !magpieIdentifier(src.ID) {
		return nil, []string{"provider_id_invalid"}, nil
	}
	if src.HasVertex {
		return nil, []string{"vertex_credentials_unsupported"}, nil
	}
	switch src.Routing {
	case "", "order", "rotate", "usage", "pace", "weight":
	default:
		return nil, []string{"provider_routing_unsupported"}, nil
	}
	switch src.Routing {
	case "":
		residuals = append(residuals, "provider_routing_smart_approximated_as_weighted")
	case "usage":
		residuals = append(residuals, "provider_routing_usage_approximated_as_weighted")
	case "pace":
		residuals = append(residuals, "provider_routing_pace_approximated_as_weighted")
	}
	if affinity := strings.ToLower(strings.TrimSpace(src.Affinity)); affinity != "off" {
		residuals = append(residuals, "provider_affinity_not_imported")
	}
	if src.Sink {
		residuals = append(residuals, "provider_rate_limit_sink_not_imported")
	}
	if src.Decide != "" {
		residuals = append(residuals, "decision_api_not_imported")
	}
	if len(src.AccountProxies) > 0 {
		residuals = append(residuals, "per_key_proxies_not_imported")
	}
	if src.HasControlSecrets {
		residuals = append(residuals, "provider_control_credentials_not_imported")
	}
	if src.HasAccountControls {
		residuals = append(residuals, "subscription_account_controls_not_imported")
	}
	for _, context := range src.Contexts {
		if context == -1 {
			residuals = append(residuals, "provider_smallest_context_not_imported")
			break
		}
	}
	if len(src.UnsupportedFields) > 0 {
		residuals = append(residuals, "provider_fields_not_imported")
	}
	endpoints, protocols, reasons, endpointResiduals := magpieEndpoints(src)
	residuals = append(residuals, endpointResiduals...)
	if len(reasons) > 0 {
		return nil, reasons, residuals
	}
	base := magpieChannelBase(endpoints)
	if base == "" {
		return nil, []string{"provider_endpoint_missing"}, residuals
	}
	useProxy, channelProxy, proxyReason := magpieProxy(src)
	if proxyReason != "" {
		return nil, []string{proxyReason}, residuals
	}
	customHeader, headerResiduals := magpieCustomHeaders(src.Headers)
	residuals = append(residuals, headerResiduals...)

	keys := magpieProviderKeys(src)
	if len(keys) == 0 {
		residuals = append(residuals, "provider_has_no_importable_keys")
	}
	provider := &magpiePlanProvider{
		SourceID: sourceTupleID("magpie-provider", src.ID), ID: src.ID,
		Name: uniqueMagpieName(src.Name, src.ID, usedNames), Enabled: !src.Off,
		BaseURL: base, Endpoints: endpoints, Protocols: protocols, Routing: src.Routing,
		AccountModels: src.AccountModels,
		UseProxy:      useProxy, ChannelProxy: channelProxy, CustomHeader: customHeader,
		Models: magpieServedModels(src.Models, groupModels),
	}
	usedCredentialNames := map[string]int{}
	for index, key := range keys {
		protocolMask, ok := magpieKeyProtocol(key.Protocol, protocols)
		if !ok {
			residuals = append(residuals, "provider_key_protocol_unsupported")
			continue
		}
		name := strings.TrimSpace(key.Name)
		if name == "" {
			if index == 0 {
				name = "default"
			} else {
				name = fmt.Sprintf("key-%d", index+1)
			}
		}
		name = uniqueCredentialName(name, index, usedCredentialNames)
		provider.Credentials = append(provider.Credentials, magpiePlanCredential{
			SourceID: sourceTupleID("magpie-credential", src.ID, name), ProviderID: src.ID,
			Name: name, Secret: key.Key, Protocols: protocolMask, Weight: key.Weight,
			Enabled: !src.Off && !key.Off,
		})
	}
	if len(src.AccountModels) > 0 {
		residuals = append(residuals, "per_key_model_scopes_applied")
	}
	return provider, nil, residuals
}

func magpieContext(p MagpieSourceProvider, model string) *int {
	if p.Contexts == nil {
		return nil
	}
	if value := p.Contexts[model]; value > 0 {
		return &value
	}
	if value := p.Contexts["*"]; value > 0 {
		return &value
	}
	return nil
}

// magpieServedModels keeps the provider's exposed models in their declared
// order and appends the models its groups name that the list left out.
func magpieServedModels(exposed, fromGroups []string) []string {
	seen := make(map[string]bool, len(exposed)+len(fromGroups))
	models := make([]string, 0, len(exposed)+len(fromGroups))
	for _, model := range exposed {
		model = strings.TrimSpace(model)
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		models = append(models, model)
	}
	for _, model := range fromGroups {
		if model == "" || seen[model] {
			continue
		}
		seen[model] = true
		models = append(models, model)
	}
	return models
}
