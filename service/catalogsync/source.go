package catalogsync

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/deliciousbuding/metapi-go/service/pricingcatalog"
)

const (
	// SourceTypeOfficial marks a preset official dataset source.
	SourceTypeOfficial = "official"
	// SourceTypeCustom marks an operator-added source.
	SourceTypeCustom = "custom"
)

// DefaultSourcePresets is the seed registry: llm-metadata (primary,
// native-provider filtered, daily rebuilt) followed by models.dev
// (fallback), then the llm-metadata newapi ratio set (same origin as
// llm-metadata; supplies the NewAPI ratio multipliers used for relay-site
// cost estimates and tiered billing metadata). A legacy
// PRICING_CATALOG_URL value that differs from both presets is inserted in
// front at seed time (see EnsureDefaults).
func DefaultSourcePresets() []pricingcatalog.SourceSpec {
	return []pricingcatalog.SourceSpec{
		{Name: "llm-metadata", URL: pricingcatalog.DefaultLLMMetadataURL, Kind: pricingcatalog.SourceKindLLMMetadata},
		{Name: "models.dev", URL: pricingcatalog.DefaultCatalogURL, Kind: pricingcatalog.SourceKindModelsDev},
		{Name: "llm-metadata ratios", URL: pricingcatalog.DefaultLLMMetadataRatioURL, Kind: pricingcatalog.SourceKindNewAPIRatios},
	}
}

// Source is one persisted registry row (wire/domain shape).
type Source struct {
	ID            int64      `json:"id"`
	Name          string     `json:"name"`
	URL           string     `json:"url"`
	Enabled       bool       `json:"enabled"`
	Type          string     `json:"type"`
	SortOrder     int        `json:"sortOrder"`
	LastSuccessAt *time.Time `json:"lastSuccessAt"`
	LastError     *string    `json:"lastError"`
	LastCount     int        `json:"lastCount"`
	LastAttemptAt *time.Time `json:"lastAttemptAt"`
}

// sourceRow is the DB scan shape: TEXT timestamps are scanned as strings and
// parsed manually (modernc/sqlite does not auto-parse RFC3339 into time.Time).
type sourceRow struct {
	ID            int64   `db:"id"`
	Name          string  `db:"name"`
	URL           string  `db:"url"`
	Enabled       bool    `db:"enabled"`
	Type          string  `db:"type"`
	SortOrder     int     `db:"sort_order"`
	LastSuccessAt *string `db:"last_success_at"`
	LastError     *string `db:"last_error"`
	LastCount     int     `db:"last_count"`
	LastAttemptAt *string `db:"last_attempt_at"`
}

func (r sourceRow) toSource() Source {
	return Source{
		ID:            r.ID,
		Name:          r.Name,
		URL:           r.URL,
		Enabled:       r.Enabled,
		Type:          r.Type,
		SortOrder:     r.SortOrder,
		LastSuccessAt: parseTime(r.LastSuccessAt),
		LastError:     r.LastError,
		LastCount:     r.LastCount,
		LastAttemptAt: parseTime(r.LastAttemptAt),
	}
}

func parseTime(value *string) *time.Time {
	if value == nil {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, *value)
	if err != nil {
		return nil
	}
	return &parsed
}

// SourceInput is the create/update payload for a source row.
type SourceInput struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	Enabled *bool  `json:"enabled"`
	Type    string `json:"type"`
	// SortOrder, when >= 0, repositions the source (update only).
	SortOrder *int `json:"sortOrder"`
}

func (in SourceInput) validate() error {
	if strings.TrimSpace(in.Name) == "" {
		return errors.New("catalogsync: source name is required")
	}
	url := strings.TrimSpace(in.URL)
	if url == "" {
		return errors.New("catalogsync: source url is required")
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return errors.New("catalogsync: source url must be http(s)")
	}
	return nil
}

// EnsureDefaults seeds the registry with the preset sources when the table
// is empty. legacyURL (the PRICING_CATALOG_URL env value) is inserted as the
// top-priority custom source when it differs from both presets — this is the
// migration of the old single-URL configuration into the registry.
func (s *Store) EnsureDefaults(ctx context.Context, legacyURL string) error {
	count := 0
	if err := s.db.GetContext(ctx, &count, s.db.Rebind(`SELECT COUNT(*) FROM catalog_sources`)); err != nil {
		return fmt.Errorf("catalogsync: count sources: %w", err)
	}
	if count > 0 {
		return nil
	}

	now := time.Now().UTC().Format(time.RFC3339)
	insert := `INSERT INTO catalog_sources (name, url, enabled, type, sort_order, last_count, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 0, ?, ?)`

	specs := DefaultSourcePresets()
	legacy := strings.TrimSpace(legacyURL)
	order := 0
	if legacy != "" && legacy != specs[0].URL && legacy != specs[1].URL {
		args := []any{"pricing-catalog (legacy env)", legacy, true, SourceTypeCustom, order, now, now}
		if _, err := s.db.ExecContext(ctx, s.db.Rebind(insert), args...); err != nil {
			return fmt.Errorf("catalogsync: seed legacy source: %w", err)
		}
		order++
	}
	for _, spec := range specs {
		args := []any{spec.Name, spec.URL, true, SourceTypeOfficial, order, now, now}
		if _, err := s.db.ExecContext(ctx, s.db.Rebind(insert), args...); err != nil {
			return fmt.Errorf("catalogsync: seed preset source %s: %w", spec.Name, err)
		}
		order++
	}
	return nil
}
