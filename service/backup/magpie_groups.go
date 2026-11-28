package backup

import (
	"fmt"
	"strings"
)

type magpiePlanGroup struct {
	SourceID     int64
	Name         string
	Mode         string
	Enabled      bool
	ActiveItemID int64
	Items        []magpiePlanGroupItem
}

type magpiePlanGroupItem struct {
	SourceID    int64
	GrantSource int64
	Priority    int
	Weight      int
}

type MagpieSkippedGroup struct {
	SourceID string   `json:"sourceId"`
	Reasons  []string `json:"reasons"`
}

func compileMagpieGroups(src *MagpieSource, plan *magpiePlan, aliases map[string]string, models map[string]map[string]bool, grants map[magpieGrantRef]magpiePlanGrant, usedNames map[string]int) []string {
	var residuals []string
	groups := make(map[string]MagpieSourceGroup, len(src.Groups))
	for _, group := range src.Groups {
		groups[group.ID] = group
	}
	for _, group := range src.Groups {
		if group.Hidden {
			plan.notImported["hiddenGroups"]++
			continue
		}
		if !magpieIdentifier(group.ID) {
			plan.skippedGroups = append(plan.skippedGroups, MagpieSkippedGroup{SourceID: sanitizeIdentifier(group.ID), Reasons: []string{"group_id_invalid"}})
			continue
		}
		switch group.Routing {
		case "", "manual", "order", "rotate", "usage", "pace", "weight":
		default:
			plan.skippedGroups = append(plan.skippedGroups, MagpieSkippedGroup{SourceID: sanitizeIdentifier(group.ID), Reasons: []string{"group_routing_unsupported"}})
			continue
		}
		members, memberResiduals := magpieGroupMembers(group, groups, aliases, models, map[string]bool{group.ID: true})
		residuals = append(residuals, memberResiduals...)
		if len(group.Matched) > 0 {
			residuals = append(residuals, "group_matched_snapshot_ignored")
		}
		if len(group.Match) > 0 {
			residuals = append(residuals, "group_match_expanded_to_snapshot")
		}
		if group.HasRules || group.Classifier != "" || group.Effort != "" {
			residuals = append(residuals, "group_rules_and_classifier_not_imported")
		}
		if affinity := strings.ToLower(strings.TrimSpace(group.Affinity)); affinity != "off" {
			residuals = append(residuals, "group_affinity_not_imported")
		}
		if group.Sink {
			residuals = append(residuals, "group_rate_limit_sink_not_imported")
		}
		if group.FirstToken != 0 || group.Patience != 0 {
			residuals = append(residuals, "group_timeouts_not_imported")
		}
		if len(group.Levels) > 0 || len(group.Fast) > 0 {
			residuals = append(residuals, "group_reasoning_controls_not_imported")
		}
		if group.Family != "" {
			residuals = append(residuals, "group_family_not_imported")
		}
		if group.Auto {
			residuals = append(residuals, "group_auto_flag_not_imported")
		}
		if len(group.UnsupportedFields) > 0 {
			residuals = append(residuals, "group_fields_not_imported")
		}
		if group.Context == -1 {
			residuals = append(residuals, "group_smallest_context_not_imported")
		}
		if group.Pick != "" && group.Routing != "manual" {
			residuals = append(residuals, "group_manual_pick_not_imported")
		}
		if len(group.Off) > 0 {
			residuals = append(residuals, "disabled_group_members_omitted")
		}
		if len(members) == 0 {
			plan.skippedGroups = append(plan.skippedGroups, MagpieSkippedGroup{SourceID: sanitizeIdentifier(group.ID), Reasons: []string{"group_has_no_servable_members"}})
			continue
		}
		pattern := "group/" + group.ID
		groupPlan := magpiePlanGroup{
			SourceID: sourceTupleID("magpie-group", group.ID),
			Name:     uniqueMagpieName(group.Name, group.ID, usedNames), Mode: "failover",
			Enabled: !group.Disabled,
		}
		strategy := "weighted"
		switch group.Routing {
		case "rotate":
			strategy = "round_robin"
		case "manual":
			groupPlan.Mode = "manual"
		case "":
			residuals = append(residuals, "group_routing_smart_approximated_as_weighted")
		case "usage":
			residuals = append(residuals, "group_routing_usage_approximated_as_weighted")
		case "pace":
			residuals = append(residuals, "group_routing_pace_approximated_as_weighted")
		}
		seenGrants := map[int64]bool{}
		pickProvider, pickModel := "", ""
		if group.Pick != "" {
			if providerID, model, _, ok := resolveMagpieMember(group.Pick, aliases, models); ok {
				pickProvider, pickModel = providerID, model
			}
		}
		for memberIndex, member := range members {
			ref := magpieGrantRef{member.ProviderID, member.Model, ""}
			provider := magpieProviderByID(plan, member.ProviderID)
			if provider == nil {
				continue
			}
			for _, credential := range provider.Credentials {
				grant, ok := grants[magpieGrantRef{ref.ProviderID, ref.Model, credential.Name}]
				if !ok || seenGrants[grant.SourceID] {
					continue
				}
				seenGrants[grant.SourceID] = true
				priority := 0
				if group.Routing == "order" {
					priority = memberIndex
				}
				item := magpiePlanGroupItem{
					SourceID:    sourceTupleID("magpie-group-item", group.ID, fmt.Sprint(memberIndex), credential.Name),
					GrantSource: grant.SourceID, Priority: priority, Weight: max(1, credential.Weight),
				}
				groupPlan.Items = append(groupPlan.Items, item)
				if group.Routing == "manual" && member.ProviderID == pickProvider && member.Model == pickModel && groupPlan.ActiveItemID == 0 {
					groupPlan.ActiveItemID = item.SourceID
				}
			}
		}
		if len(groupPlan.Items) == 0 {
			plan.skippedGroups = append(plan.skippedGroups, MagpieSkippedGroup{SourceID: sanitizeIdentifier(group.ID), Reasons: []string{"group_has_no_importable_grants"}})
			continue
		}
		if groupPlan.Mode == "manual" && groupPlan.ActiveItemID == 0 {
			groupPlan.ActiveItemID = groupPlan.Items[0].SourceID
			residuals = append(residuals, "manual_group_pick_defaulted_to_first_member")
		}
		var context *int
		if group.Context > 0 {
			value := group.Context
			context = &value
		}
		plan.routes = append(plan.routes, magpiePlanRoute{
			SourceID: sourceTupleID("magpie-route", pattern), Pattern: pattern,
			DisplayName: groupPlan.Name, Strategy: strategy, Enabled: groupPlan.Enabled,
			Context: context, Group: groupPlan,
		})
	}
	return residuals
}
