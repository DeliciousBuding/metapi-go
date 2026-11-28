package upstream

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"
)

type lifecycleNode struct {
	ID     int64  `db:"id"`
	Origin string `db:"origin_key"`
	Parent int64  `db:"parent"`
	Other  int64  `db:"other"`
}
type lifecyclePair struct {
	RouteID int64 `db:"route_id"`
	GroupID int64 `db:"group_id"`
}
type lifecycleMapping struct {
	Origin   string `db:"origin_key"`
	Entity   string `db:"entity_type"`
	SourceID int64  `db:"source_id"`
	TargetID int64  `db:"target_id"`
}

// DeletionPlan is a snapshot for one locked transaction, never another transaction.
type DeletionPlan struct {
	Preview       DeletionPreview
	ids           map[Kind]map[int64]bool
	nodes         map[Kind][]lifecycleNode
	mappings      []lifecycleMapping
	routeChannels []int64
	routeSources  []int64
	keys          []routeKeyChange
	activeGroups  []lifecycleNode
}

func (p *DeletionPlan) IncludesOtherOrigins(origin string) bool {
	for kind, nodes := range p.nodes {
		for _, node := range nodes {
			if p.ids[kind][node.ID] && node.Origin != "" && node.Origin != origin {
				return true
			}
		}
	}
	return false
}

func (p *DeletionPlan) expandCascade(pairs []lifecyclePair) map[int64]bool {
	for _, pair := range pairs {
		if p.ids[KindRoute][pair.RouteID] || p.ids[KindGroup][pair.GroupID] {
			p.ids[KindRoute][pair.RouteID] = true
			p.ids[KindGroup][pair.GroupID] = true
		}
	}
	for _, kind := range []Kind{KindModel, KindCredential} {
		for _, n := range p.nodes[kind] {
			if p.ids[KindChannel][n.Parent] {
				p.ids[kind][n.ID] = true
			}
		}
	}
	for _, n := range p.nodes[KindGrant] {
		if p.ids[KindModel][n.Parent] || p.ids[KindCredential][n.Other] {
			p.ids[KindGrant][n.ID] = true
		}
	}
	affectedGroups := map[int64]bool{}
	for _, n := range p.nodes[KindMember] {
		if p.ids[KindGroup][n.Parent] || p.ids[KindGrant][n.Other] {
			p.ids[KindMember][n.ID] = true
		}
		if p.ids[KindMember][n.ID] {
			affectedGroups[n.Parent] = true
		}
	}
	affectedRoutes := map[int64]bool{}
	for id := range p.ids[KindRoute] {
		affectedRoutes[id] = true
	}
	for _, pair := range pairs {
		if affectedGroups[pair.GroupID] {
			affectedRoutes[pair.RouteID] = true
		}
	}
	for _, g := range p.nodes[KindGroup] {
		if p.ids[KindMember][g.Parent] && !p.ids[KindGroup][g.ID] {
			p.activeGroups = append(p.activeGroups, g)
		}
	}
	return affectedRoutes
}

func (p *DeletionPlan) summarizeImpact(rootCount int, affectedRoutes map[int64]bool) error {
	deleted := map[Kind][]lifecycleNode{}
	total := 0
	for _, spec := range deletionEntities {
		p.Preview.Counts[spec.label] = len(p.ids[spec.kind])
		total += len(p.ids[spec.kind])
		for _, n := range p.nodes[spec.kind] {
			if p.ids[spec.kind][n.ID] {
				deleted[spec.kind] = append(deleted[spec.kind], n)
			}
		}
	}
	p.Preview.Counts["routeChannels"] = len(p.routeChannels)
	p.Preview.Counts["routeGroupSources"] = len(p.routeSources)
	p.Preview.Counts["downstreamKeys"] = len(p.keys)
	p.Preview.Counts["sourceMappings"] = len(p.mappings)
	p.Preview.AffectedRouteIDs = sortedIDs(affectedRoutes)
	p.Preview.RequiresCascade = total > rootCount || len(p.routeChannels)+len(p.routeSources)+len(p.keys) > 0
	// Encode only identities and relationship/policy inputs, never credentials.
	encoded, err := json.Marshal(struct {
		Nodes                     map[Kind][]lifecycleNode
		Mappings                  []lifecycleMapping
		Routes, Channels, Sources []int64
		Keys                      []routeKeyChange
		Active                    []lifecycleNode
	}{deleted, p.mappings, p.Preview.AffectedRouteIDs, p.routeChannels, p.routeSources, p.keys, p.activeGroups})
	if err != nil {
		return err
	}
	sum := sha256.Sum256(encoded)
	p.Preview.Revision = hex.EncodeToString(sum[:])
	return nil
}

func sortedIDs(ids map[int64]bool) []int64 {
	out := make([]int64, 0, len(ids))
	for id := range ids {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
