// Package upstream owns transactional changes to the direct-upstream graph.
package upstream

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/deliciousbuding/metapi-go/store"
	"github.com/jmoiron/sqlx"
)

func PreviewDeletion(ctx context.Context, db *store.DB, kind Kind, id int64) (*DeletionPreview, error) {
	tx, err := db.BeginTxx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	plan, err := PlanDeletionTx(ctx, tx, []Reference{{kind, id}})
	if err != nil {
		return nil, err
	}
	return &plan.Preview, nil
}

func Delete(ctx context.Context, db *store.DB, kind Kind, id int64, options DeleteOptions) (*DeletionResult, error) {
	tx, err := db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err = LockLifecycleTx(ctx, tx); err != nil {
		return nil, err
	}
	plan, err := PlanDeletionTx(ctx, tx, []Reference{{kind, id}})
	if err != nil {
		return nil, err
	}
	result := &DeletionResult{DeletionPreview: plan.Preview}
	unpairedRoute := options.AllowUnpairedRoute && kind == KindRoute && plan.Preview.Counts["groups"] == 0
	if plan.Preview.RequiresCascade && !unpairedRoute && (!options.Cascade || options.ExpectedRevision == "") {
		return result, ErrConfirmationRequired
	}
	if options.ExpectedRevision != "" && options.ExpectedRevision != plan.Preview.Revision {
		return result, ErrRevisionMismatch
	}
	result.OnlyDeletedRouteKeys, err = ApplyDeletionTx(ctx, tx, plan)
	if err != nil {
		return nil, err
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return result, nil
}

// PlanDeletionTx follows relationships regardless of origin. An imported parent
// may have native children, and a grant may serve members in another origin.
func PlanDeletionTx(ctx context.Context, tx *sqlx.Tx, roots []Reference) (*DeletionPlan, error) {
	p := &DeletionPlan{ids: map[Kind]map[int64]bool{}, nodes: map[Kind][]lifecycleNode{}, Preview: DeletionPreview{Kind: "source", Counts: map[string]int{}, AffectedRouteIDs: []int64{}}}
	queries := map[Kind]string{
		KindChannel:    `SELECT id,origin_key,0 AS parent,0 AS other FROM upstream_channels`,
		KindModel:      `SELECT id,origin_key,channel_id AS parent,0 AS other FROM upstream_models`,
		KindCredential: `SELECT id,origin_key,channel_id AS parent,0 AS other FROM upstream_credentials`,
		KindGrant:      `SELECT id,origin_key,model_id AS parent,credential_id AS other FROM upstream_grants`,
		KindGroup:      `SELECT id,origin_key,active_item_id AS parent,0 AS other FROM upstream_groups`,
		KindMember:     `SELECT id,origin_key,group_id AS parent,grant_id AS other FROM upstream_group_items`,
		KindRoute:      `SELECT id,'' AS origin_key,0 AS parent,0 AS other FROM token_routes`,
	}
	all := map[Kind]map[int64]bool{}
	for _, spec := range deletionEntities {
		var rows []lifecycleNode
		if err := tx.SelectContext(ctx, &rows, queries[spec.kind]+" ORDER BY id"); err != nil {
			return nil, err
		}
		p.nodes[spec.kind] = rows
		p.ids[spec.kind] = map[int64]bool{}
		all[spec.kind] = map[int64]bool{}
		for _, row := range rows {
			all[spec.kind][row.ID] = true
		}
	}
	for _, root := range roots {
		if root.ID <= 0 || !all[root.Kind][root.ID] {
			return nil, ErrNotFound
		}
		p.ids[root.Kind][root.ID] = true
	}
	if len(roots) == 1 {
		p.Preview.Kind = roots[0].Kind
		p.Preview.ID = roots[0].ID
	}
	var pairs []lifecyclePair
	if err := tx.SelectContext(ctx, &pairs, `SELECT route_id,group_id FROM upstream_route_groups ORDER BY route_id`); err != nil {
		return nil, err
	}
	affectedRoutes := p.expandCascade(pairs)
	var routeChannels []struct {
		ID      int64 `db:"id"`
		RouteID int64 `db:"route_id"`
	}
	if err := tx.SelectContext(ctx, &routeChannels, `SELECT id,route_id FROM route_channels ORDER BY id`); err != nil {
		return nil, err
	}
	for _, row := range routeChannels {
		if p.ids[KindRoute][row.RouteID] {
			p.routeChannels = append(p.routeChannels, row.ID)
		}
	}
	var sources []struct {
		ID       int64 `db:"id"`
		GroupID  int64 `db:"group_route_id"`
		SourceID int64 `db:"source_route_id"`
	}
	if err := tx.SelectContext(ctx, &sources, `SELECT id,group_route_id,source_route_id FROM route_group_sources ORDER BY id`); err != nil {
		return nil, err
	}
	for _, row := range sources {
		if p.ids[KindRoute][row.GroupID] || p.ids[KindRoute][row.SourceID] {
			p.routeSources = append(p.routeSources, row.ID)
			affectedRoutes[row.GroupID] = true
		}
	}
	var mappings []lifecycleMapping
	if err := tx.SelectContext(ctx, &mappings, `SELECT origin_key,entity_type,source_id,target_id FROM external_source_ids ORDER BY origin_key,entity_type,source_id,target_id`); err != nil {
		return nil, err
	}
	for _, m := range mappings {
		if kind, ok := KindForSourceEntity(m.Entity); ok && p.ids[kind][m.TargetID] {
			p.mappings = append(p.mappings, m)
		}
	}
	var err error
	p.keys, err = loadRouteKeyChanges(ctx, tx, p.ids[KindRoute])
	if err != nil {
		return nil, err
	}
	if err := p.summarizeImpact(len(roots), affectedRoutes); err != nil {
		return nil, err
	}
	return p, nil
}

// ValidateSourceReferencesTx checks root ownership before replacement. Descendant
// origins are intentionally unrestricted, but must be present in its preview.
func ValidateSourceReferencesTx(ctx context.Context, tx *sqlx.Tx, origin string, roots []Reference) error {
	for _, root := range roots {
		var count int
		query := ""
		if root.Kind == KindRoute {
			query = `SELECT COUNT(*) FROM upstream_route_groups rg JOIN upstream_groups g ON g.id=rg.group_id WHERE rg.route_id=? AND g.origin_key=?`
		} else {
			for _, spec := range deletionEntities {
				if spec.kind == root.Kind {
					query = "SELECT COUNT(*) FROM " + spec.table + " WHERE id=? AND origin_key=?"
					break
				}
			}
		}
		if query == "" {
			return ErrNotFound
		}
		if err := tx.GetContext(ctx, &count, tx.Rebind(query), root.ID, origin); err != nil {
			return err
		}
		if count != 1 {
			return fmt.Errorf("imported entity ownership changed; source replacement requires review")
		}
	}
	return nil
}

func deleteIDs(ctx context.Context, tx *sqlx.Tx, table string, ids []int64) error {
	for start := 0; start < len(ids); start += 400 {
		end := start + 400
		if end > len(ids) {
			end = len(ids)
		}
		query, args, err := sqlx.In("DELETE FROM "+table+" WHERE id IN (?)", ids[start:end])
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, tx.Rebind(query), args...); err != nil {
			return err
		}
	}
	return nil
}

// ApplyDeletionTx is the sole graph deletion owner used by API deletion and
// source replacement. The caller owns locking, confirmation and commit.
func ApplyDeletionTx(ctx context.Context, tx *sqlx.Tx, p *DeletionPlan) ([]int64, error) {
	for _, g := range p.activeGroups {
		if _, err := tx.ExecContext(ctx, tx.Rebind(`UPDATE upstream_groups SET active_item_id=0 WHERE id=? AND active_item_id=?`), g.ID, g.Parent); err != nil {
			return nil, err
		}
	}
	if err := deleteIDs(ctx, tx, "route_group_sources", p.routeSources); err != nil {
		return nil, err
	}
	if err := deleteIDs(ctx, tx, "route_channels", p.routeChannels); err != nil {
		return nil, err
	}
	onlyDeleted, err := applyRouteKeyChanges(ctx, tx, p.keys)
	if err != nil {
		return nil, err
	}
	for _, spec := range deletionEntities {
		if err := deleteIDs(ctx, tx, spec.table, sortedIDs(p.ids[spec.kind])); err != nil {
			return nil, err
		}
	}
	for _, mapping := range p.mappings {
		if _, err := tx.ExecContext(ctx, tx.Rebind(`DELETE FROM external_source_ids WHERE origin_key=? AND entity_type=? AND source_id=? AND target_id=?`), mapping.Origin, mapping.Entity, mapping.SourceID, mapping.TargetID); err != nil {
			return nil, err
		}
	}
	return onlyDeleted, nil
}
