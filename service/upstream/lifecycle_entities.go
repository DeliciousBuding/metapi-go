package upstream

import (
	"errors"
)

type Kind string

const (
	KindChannel    Kind = "channel"
	KindModel      Kind = "model"
	KindCredential Kind = "credential"
	KindGrant      Kind = "grant"
	KindGroup      Kind = "group"
	KindMember     Kind = "member"
	KindRoute      Kind = "route"
)

var (
	ErrNotFound             = errors.New("upstream entity not found")
	ErrConfirmationRequired = errors.New("related entities require cascade confirmation and expectedRevision")
	ErrRevisionMismatch     = errors.New("deletion impact changed; review a fresh preview")
)

type Reference struct {
	Kind Kind  `json:"kind"`
	ID   int64 `json:"id"`
}

type DeletionPreview struct {
	Kind             Kind           `json:"kind"`
	ID               int64          `json:"id"`
	Counts           map[string]int `json:"counts"`
	AffectedRouteIDs []int64        `json:"affectedRouteIds"`
	Revision         string         `json:"revision"`
	RequiresCascade  bool           `json:"requiresCascade"`
}

type DeleteOptions struct {
	// AllowUnpairedRoute preserves native route deletion without cascade confirmation.
	AllowUnpairedRoute bool
	Cascade            bool
	ExpectedRevision   string
}

type DeletionResult struct {
	DeletionPreview
	OnlyDeletedRouteKeys []int64 `json:"downstreamKeysWithOnlyDeletedRoutes,omitempty"`
}

type entitySpec struct {
	kind         Kind
	table, label string
	aliases      []string
}

var deletionEntities = []entitySpec{
	{KindMember, "upstream_group_items", "members", []string{"group_items", "upstream_group_items"}},
	{KindGroup, "upstream_groups", "groups", []string{"groups", "upstream_groups"}},
	{KindGrant, "upstream_grants", "grants", []string{"channel_grants", "upstream_grants"}},
	{KindModel, "upstream_models", "models", []string{"channel_models", "upstream_models"}},
	{KindCredential, "upstream_credentials", "credentials", []string{"channel_keys", "upstream_credentials"}},
	{KindChannel, "upstream_channels", "channels", []string{"channels", "upstream_channels"}},
	{KindRoute, "token_routes", "routes", []string{"token_routes"}},
}

func KindForSourceEntity(entity string) (Kind, bool) {
	for _, spec := range deletionEntities {
		for _, alias := range spec.aliases {
			if entity == alias {
				return spec.kind, true
			}
		}
	}
	return "", false
}
