// Package catalogsync owns the model-catalog data source registry: a
// DB-persisted, ordered list of catalog sources (llm-metadata / models.dev
// presets plus operator-added custom URLs) that are fetched in order and
// merged first-wins into the runtime catalog snapshot consumed by routing
// and the models marketplace.
package catalogsync

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"
)

// Store is the DB registry for catalog sources. Manager embeds it so CRUD
// goes through one owner that also re-syncs the runtime provider.
type Store struct {
	db *sqlx.DB
}

// NewStore builds a registry store on the runtime DB.
func NewStore(db *sqlx.DB) *Store {
	return &Store{db: db}
}

const sourceColumns = `id, name, url, enabled, type, sort_order, last_success_at, last_error, last_count, last_attempt_at`

// ListSources returns all registry rows in fetch order (sort_order, id).
func (s *Store) ListSources(ctx context.Context) ([]Source, error) {
	rows := []sourceRow{}
	query := s.db.Rebind(`SELECT ` + sourceColumns + ` FROM catalog_sources ORDER BY sort_order ASC, id ASC`)
	if err := s.db.SelectContext(ctx, &rows, query); err != nil {
		return nil, fmt.Errorf("catalogsync: list sources: %w", err)
	}
	out := make([]Source, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.toSource())
	}
	return out, nil
}

// CreateSource inserts a new source at the end of the fetch order.
func (s *Store) CreateSource(ctx context.Context, in SourceInput) (Source, error) {
	if err := in.validate(); err != nil {
		return Source{}, err
	}
	if in.Type != SourceTypeOfficial {
		in.Type = SourceTypeCustom
	}
	enabled := in.Enabled == nil || *in.Enabled

	now := time.Now().UTC().Format(time.RFC3339)
	var maxOrder int
	if err := s.db.GetContext(ctx, &maxOrder, s.db.Rebind(`SELECT COALESCE(MAX(sort_order), -1) FROM catalog_sources`)); err != nil {
		return Source{}, fmt.Errorf("catalogsync: max sort_order: %w", err)
	}
	order := maxOrder + 1

	query := s.db.Rebind(
		`INSERT INTO catalog_sources (name, url, enabled, type, sort_order, last_count, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, 0, ?, ?)`)
	args := []any{strings.TrimSpace(in.Name), strings.TrimSpace(in.URL), enabled, in.Type, order, now, now}

	// pgx's stdlib driver does not implement LastInsertId; use RETURNING on
	// Postgres (same split as handler/admin/token_routes.go execInsertID).
	var id int64
	if s.db.DriverName() == "pgx" {
		if err := s.db.QueryRowxContext(ctx, query+" RETURNING id", args...).Scan(&id); err != nil {
			return Source{}, fmt.Errorf("catalogsync: create source id: %w", err)
		}
	} else {
		result, err := s.db.ExecContext(ctx, query, args...)
		if err != nil {
			return Source{}, fmt.Errorf("catalogsync: create source: %w", err)
		}
		insertedID, err := result.LastInsertId()
		if err != nil {
			return Source{}, fmt.Errorf("catalogsync: create source id: %w", err)
		}
		id = insertedID
	}
	return s.getSource(ctx, id)
}

// UpdateSource patches name/url/enabled/type/sortOrder of a source. Passing
// sortOrder repositions the row (other rows are shifted to keep the order
// contiguous).
func (s *Store) UpdateSource(ctx context.Context, id int64, in SourceInput) (Source, error) {
	existing, err := s.getSource(ctx, id)
	if err != nil {
		return existing, err
	}
	merged := SourceInput{
		Name:      existing.Name,
		URL:       existing.URL,
		Enabled:   &existing.Enabled,
		Type:      existing.Type,
		SortOrder: &existing.SortOrder,
	}
	if strings.TrimSpace(in.Name) != "" {
		merged.Name = strings.TrimSpace(in.Name)
	}
	if strings.TrimSpace(in.URL) != "" {
		merged.URL = strings.TrimSpace(in.URL)
	}
	if in.Enabled != nil {
		merged.Enabled = in.Enabled
	}
	if in.Type == SourceTypeOfficial || in.Type == SourceTypeCustom {
		merged.Type = in.Type
	}
	if in.SortOrder != nil {
		merged.SortOrder = in.SortOrder
	}
	if err := merged.validate(); err != nil {
		return existing, err
	}

	now := time.Now().UTC().Format(time.RFC3339)
	if *merged.SortOrder != existing.SortOrder {
		if err := s.reposition(ctx, id, *merged.SortOrder, now); err != nil {
			return existing, err
		}
	}
	_, err = s.db.ExecContext(ctx, s.db.Rebind(
		`UPDATE catalog_sources SET name = ?, url = ?, enabled = ?, type = ?, sort_order = ?, updated_at = ? WHERE id = ?`),
		strings.TrimSpace(merged.Name), strings.TrimSpace(merged.URL), *merged.Enabled, merged.Type, *merged.SortOrder, now, id)
	if err != nil {
		return existing, fmt.Errorf("catalogsync: update source: %w", err)
	}
	return s.getSource(ctx, id)
}

// reposition moves a row to the requested position, shifting the rows in
// between. position < 0 pins to the front, values beyond the tail pin to the
// end.
func (s *Store) reposition(ctx context.Context, id int64, position int, now string) error {
	rows, err := s.ListSources(ctx)
	if err != nil {
		return err
	}
	if position < 0 {
		position = 0
	}
	maxPos := len(rows) - 1
	if position > maxPos {
		position = maxPos
	}

	// Remove the moving row, then re-insert at position.
	ordered := make([]int64, 0, len(rows))
	for _, row := range rows {
		if row.ID == id {
			continue
		}
		ordered = append(ordered, row.ID)
	}
	if position > len(ordered) {
		position = len(ordered)
	}
	ordered = append(ordered[:position], append([]int64{id}, ordered[position:]...)...)

	// Renumber contiguously so sort_order stays gap-free.
	for i, rowID := range ordered {
		_, err := s.db.ExecContext(ctx, s.db.Rebind(
			`UPDATE catalog_sources SET sort_order = ?, updated_at = ? WHERE id = ?`), i, now, rowID)
		if err != nil {
			return fmt.Errorf("catalogsync: reposition source: %w", err)
		}
	}
	return nil
}

// DeleteSource removes a registry row.
func (s *Store) DeleteSource(ctx context.Context, id int64) error {
	result, err := s.db.ExecContext(ctx, s.db.Rebind(`DELETE FROM catalog_sources WHERE id = ?`), id)
	if err != nil {
		return fmt.Errorf("catalogsync: delete source: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("catalogsync: delete source rows: %w", err)
	}
	if affected == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) getSource(ctx context.Context, id int64) (Source, error) {
	var row sourceRow
	err := s.db.GetContext(ctx, &row, s.db.Rebind(`SELECT `+sourceColumns+` FROM catalog_sources WHERE id = ?`), id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Source{}, sql.ErrNoRows
		}
		return Source{}, fmt.Errorf("catalogsync: get source: %w", err)
	}
	return row.toSource(), nil
}
