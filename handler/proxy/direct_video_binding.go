package proxyhandler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/deliciousbuding/metapi-go/auth"
	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/store"
)

// Identity stores references and hashes only. In particular, credential values
// never enter proxy_video_tasks; the credential resolver owns rotation.
type directVideoIdentity struct {
	Version           int    `json:"version"`
	Protocol          int    `json:"protocol,omitempty"`
	Owner             string `json:"owner"`
	RouteID           int64  `json:"routeId"`
	GroupID           int64  `json:"groupId"`
	ItemID            int64  `json:"itemId"`
	ChannelID         int64  `json:"channelId"`
	GrantID           int64  `json:"grantId"`
	CredentialID      int64  `json:"credentialId"`
	ModelID           int64  `json:"modelId"`
	EndpointHash      string `json:"endpointHash"`
	SourcePublicID    string `json:"sourcePublicId,omitempty"`
	DriverKey         string `json:"driverKey,omitempty"`
	DriverFingerprint string `json:"driverFingerprint,omitempty"`
	DriverBindingHash string `json:"driverBindingHash,omitempty"`
}

func directVideoOwner(pac *auth.ProxyAuthContext) string {
	return auth.DirectVideoTaskOwner(pac)
}

func directVideoTaskProtocol(identity directVideoIdentity) int {
	if identity.Version == 1 && identity.Protocol == 0 {
		return store.DirectProtocolVideo
	}
	return identity.Protocol
}

func directVideoSelectedEndpoint(d *store.DirectUpstreamCandidate) (int, *store.DirectEndpoint) {
	order := d.ProtocolOrder
	if len(order) == 0 {
		order = store.DirectProtocolOrder{store.DirectProtocolVideo, store.DirectProtocolSeedanceVideo, store.DirectProtocolZenmuxVideo}
	}
	for _, bit := range order {
		if bit&store.DirectVideoProtocols != 0 && d.Protocols&bit != 0 {
			if endpoint := d.Endpoints.ForProtocol(bit); endpoint != nil {
				return bit, endpoint
			}
		}
	}
	return 0, nil
}

// Pin a request-local candidate before the dispatcher chooses its wire adapter.
// Member reordering must not send an existing task to another provider format.
func pinDirectVideoTaskCandidate(ctx *Ctx, selected *routing.SelectedChannel) (*routing.SelectedChannel, error) {
	if ctx == nil || ctx.videoTask == nil {
		return selected, nil
	}
	if selected == nil || selected.Direct == nil {
		return nil, errDirectVideoUnavailable
	}
	bit := directVideoTaskProtocol(ctx.videoTask.Identity)
	d := selected.Direct
	if bit&store.DirectVideoProtocols == 0 || d.Protocols&bit == 0 || d.Endpoints.ForProtocol(bit) == nil {
		return nil, errDirectVideoUnavailable
	}
	if len(d.ProtocolOrder) != 0 {
		found := false
		for _, allowed := range d.ProtocolOrder {
			found = found || allowed == bit
		}
		if !found {
			return nil, errDirectVideoUnavailable
		}
	}
	copy, direct := *selected, *d
	direct.ProtocolOrder = store.DirectProtocolOrder{bit}
	copy.Direct = &direct
	return &copy, nil
}

func videoIdentity(ctx *Ctx, d *store.DirectUpstreamCandidate) directVideoIdentity {
	// Endpoint/auth/config changes may point the same task ID at another tenant.
	// Secret is deliberately excluded: rotating a credential keeps its identity.
	protocol, endpoint := directVideoSelectedEndpoint(d)
	config, _ := json.Marshal(struct {
		Endpoint                            *store.DirectEndpoint
		Provider, Kind, Headers, Parameters string
	}{endpoint, d.Provider, d.CredentialKind, d.CustomHeader, d.ParamOverride})
	hash := sha256.Sum256(config)
	identity := directVideoIdentity{Version: 2, Protocol: protocol, Owner: directVideoOwner(ctx.Auth),
		RouteID: d.RouteID, GroupID: d.GroupID, ItemID: d.ItemID,
		ChannelID: d.ChannelID, GrantID: d.GrantID, CredentialID: d.CredentialID,
		ModelID: d.ModelID, EndpointHash: hex.EncodeToString(hash[:])}
	if protocol == store.DirectProtocolVideo && (ctx.videoTask == nil || ctx.videoTask.Identity.Version == 1) {
		// Keep ordinary Video tasks readable by the previous binary during a
		// rolling upgrade; only native formats require the extended identity.
		identity.Version, identity.Protocol = 1, 0
	}
	if ctx.videoTask != nil {
		identity.SourcePublicID = ctx.videoTask.Identity.SourcePublicID
	}
	if binding := d.RequestConfig.Provider; binding != nil {
		for _, entry := range d.Endpoints.Entries() {
			if entry.Protocol != protocol {
				continue
			}
			for _, allowed := range binding.Protocols {
				if allowed != entry.Key {
					continue
				}
				identity.Version, identity.Protocol, identity.DriverKey = 3, protocol, binding.Key
				config, _ := json.Marshal([]any{endpoint, d.Provider, d.CredentialKind, d.CustomHeader, d.ParamOverride, d.RequestConfig.Config})
				configHash := sha256.Sum256(config)
				identity.EndpointHash = hex.EncodeToString(configHash[:])
				raw, _ := json.Marshal([]any{binding.Key, entry.Key, binding.Options})
				sum := sha256.Sum256(raw)
				identity.DriverBindingHash = hex.EncodeToString(sum[:])
				identity.DriverFingerprint = ctx.videoDriverFingerprint
				if ctx.videoTask != nil {
					identity.DriverFingerprint = ctx.videoTask.Identity.DriverFingerprint
				}
			}
		}
	}
	return identity
}

// Called after selection and before any upstream I/O. Reading the graph here
// also rejects disabled/deleted entities while the router cache is still warm.
func validateVideoTaskSelection(ctx *Ctx, selected *routing.SelectedChannel, path string) error {
	if ctx == nil || selected == nil || !strings.HasPrefix(path, "/v1/videos") {
		return nil
	}
	if selected.Direct == nil {
		if ctx.videoTask != nil {
			return errDirectVideoUnavailable
		}
		return nil
	}
	if path != "/v1/videos" && ctx.videoTask == nil {
		return errDirectVideoUnavailable
	}
	d := selected.Direct
	protocol, endpoint := directVideoSelectedEndpoint(d)
	if ctx.IsStream || directVideoOwner(ctx.Auth) == "" || endpoint == nil ||
		(protocol == store.DirectProtocolVideo && endpoint.Profile != "") ||
		(protocol == store.DirectProtocolSeedanceVideo && endpoint.Profile != "seedance-video") ||
		(protocol == store.DirectProtocolZenmuxVideo && endpoint.Profile != "zenmux-video") {
		return errDirectVideoUnavailable
	}
	want := videoIdentity(ctx, d)
	if ctx.videoTask != nil && (ctx.videoTask.Identity != want || selected.ActualModel != ctx.videoTask.ActualModel) {
		return errDirectVideoUnavailable
	}
	db := ctx.db
	if db == nil {
		return errors.New("video task storage is unavailable")
	}
	// Use the routing owner's full policy/matcher logic with a request-local
	// cache. Loading channels by their old route ID alone misses route renames
	// and explicit-group changes while another worker retains an old match.
	policy := RoutingPolicyFromAuth(ctx.Policy)
	policy.RequiredUpstreamProtocol = protocol
	policy.AllowUpstreamProtocolConversion = false
	selector := routing.NewChannelSelector(service.NewProxyRoutingStore(db), routing.NewRouteCache(0),
		0, routing.RoutingWeightsConfig{}, nil, 1, nil)
	fresh, err := selector.SelectPreferredChannel(context.Background(), ctx.RequestedModel, -d.ItemID, policy, nil)
	if err != nil || fresh == nil || fresh.Direct == nil {
		return errDirectVideoUnavailable
	}
	// The fresh selector checks current grant/member authorization. Its order
	// may differ; compare the same actual endpoint after that authorization.
	freshCopy, directCopy := *fresh, *fresh.Direct
	directCopy.ProtocolOrder = store.DirectProtocolOrder{protocol}
	freshCopy.Direct = &directCopy
	if videoIdentity(ctx, freshCopy.Direct) != want || freshCopy.ActualModel != selected.ActualModel {
		return errDirectVideoUnavailable
	}
	return nil
}
