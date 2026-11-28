package routing

import (
	"time"

	"github.com/deliciousbuding/metapi-go/store"
)

func explainSelectionFromMatch(selector *ChannelSelector, match *RouteMatch, requestedModel string, excludeChannelIDs []int64, policy DownstreamRoutingPolicy, configuredMaxSec int) RouteDecisionExplanation {
	if match == nil {
		return RouteDecisionExplanation{
			RequestedModel: requestedModel,
			ActualModel:    requestedModel,
			Matched:        false,
			Summary:        []string{"未匹配到启用的路由"},
			Candidates:     nil,
		}
	}

	requestedByDisplayName := IsRouteDisplayNameMatch(requestedModel, match.Route.DisplayName)
	bypassSourceModelCheck := requestedByDisplayName
	mappedModel := ResolveMappedModel(requestedModel, match.Route.ModelMapping)
	strategy := effectiveStrategy(match.Route, policy)

	nowISO := time.Now().UTC().Format(time.RFC3339)
	nowMs := time.Now().UnixMilli()
	summary := []string{
		"命中路由：" + match.Route.ModelPattern,
	}
	switch strategy {
	case StrategyRoundRobin:
		summary = append(summary, "路由策略：轮询")
	case StrategyStableFirst:
		summary = append(summary, "路由策略：稳定优先")
	case StrategyLeastBusy:
		summary = append(summary, "路由策略：最少繁忙")
	case StrategyLowestLatency:
		summary = append(summary, "路由策略：最低延迟")
	case StrategyLowestCost:
		summary = append(summary, "路由策略：最低成本")
	default:
		summary = append(summary, "路由策略：按权重随机")
	}
	if requestedByDisplayName {
		summary = append(summary, "按显示名命中："+NormalizeRouteDisplayName(match.Route.DisplayName))
		summary = append(summary, "显示名仅用于聚合展示，实际转发模型按选中通道来源模型决定")
	}

	var candidates []RouteDecisionCandidate
	var available []RouteChannelCandidate

	for _, row := range match.Channels {
		row, associationBlocker := resolveAssociationCandidate(row, policy)
		streamBlocker := streamPolicyBlocker(row, policy)
		// The execution owner produces codes and legacy messages together.
		// Missing protocol remains fail-closed in execution, but is an unknown
		// dimension in a preview, not proof that a grant is unauthorized.
		blockers := selector.getCandidateBlockers(row, requestedModel, bypassSourceModelCheck, excludeChannelIDs, nowISO, policy)
		if associationBlocker.Code != "" {
			blockers = append([]CandidateBlocker{associationBlocker}, blockers...)
		}
		reasons := make([]string, 0, len(blockers))
		filtered := make([]CandidateBlocker, 0, len(blockers))
		for _, blocker := range blockers {
			if blocker.Code != "protocol_context_missing" && blocker.Code != "association_context_missing" && blocker.Code != "stream_context_missing" {
				filtered = append(filtered, blocker)
				reasons = append(reasons, blocker.Message)
			}
		}
		eligibility := "eligible"
		if policy.RequiredUpstreamProtocol == 0 || associationBlocker.Code == "association_context_missing" || streamBlocker.Code == "stream_context_missing" {
			eligibility = "notEvaluated"
		}
		if len(filtered) > 0 {
			eligibility = "blocked"
		}
		eligible := eligibility == "eligible"
		recentlyFailed := false
		if strategy != StrategyRoundRobin {
			recentlyFailed = IsChannelRecentlyFailed(row.Channel.FailCount, row.Channel.LastFailAt, nowMs, configuredMaxSec)
		}
		candidate := RouteDecisionCandidate{
			ChannelRateLimit:           selector.limitSnapshot(row),
			StreamContextRequired:      streamBlocker.Code == "stream_context_missing",
			AssociationContextRequired: associationBlocker.Code == "association_context_missing",
			Eligibility:                eligibility,
			Blockers:                   filtered,
			ChannelID:                  row.Channel.ID,
			AccountID:                  row.Account.ID,
			Username:                   formatUsername(row.Account.Username, row.Account.ID),
			SiteName:                   formatSiteName(row.Site.Name),
			TokenName:                  getTokenName(row.Token),
			Priority:                   row.Channel.PriorityOrZero(),
			Weight:                     row.Channel.WeightOrZero(),
			Eligible:                   eligible,
			RecentlyFailed:             recentlyFailed,
			CooldownUntil:              row.Channel.CooldownUntil,
			AvoidedByRecentFailure:     false,
			Probability:                0,
			Reason:                     formatReasons(reasons),
		}
		if eligibility == "notEvaluated" {
			candidate.Reason = "请求上下文未完整指定，候选资格未完整评估"
		}
		setCandidateIdentity(&candidate, row, requestedModel, match.Route.DisplayName, mappedModel)
		if IsOAuthRouteUnitCandidate(row) {
			candidate.OAuthMembers = explainRouteUnitMembers(selector, row, nowISO, policy)
		}
		candidates = append(candidates, candidate)
		if eligible {
			available = append(available, row)
		}
	}

	if streamPolicyPrefersNative(available, policy) {
		required := make(map[int64]bool)
		for _, row := range available {
			if row.Direct != nil && row.Direct.StreamPolicy == store.DirectStreamRequire {
				required[row.Channel.ID] = true
			}
		}
		for i := range candidates {
			if required[candidates[i].ChannelID] {
				candidates[i].Eligible = false
				candidates[i].Eligibility = "blocked"
				blocker := CandidateBlocker{"stream_native_preferred", "an authorized native non-streaming candidate is available"}
				candidates[i].Blockers = append(candidates[i].Blockers, blocker)
				candidates[i].Reason = blocker.Message
			}
		}
		available = filterStreamPolicyCandidates(available, policy)
	}
	if len(available) == 0 {
		if policy.RequiredUpstreamProtocol == 0 {
			summary = append(summary, "缺少请求协议，候选资格未完整评估")
		} else {
			summary = append(summary, "候选过滤检查未发现可用通道")
		}
		return RouteDecisionExplanation{
			RequestedModel:  requestedModel,
			ActualModel:     mappedModel,
			Matched:         true,
			RouteID:         &match.Route.ID,
			ModelPattern:    match.Route.ModelPattern,
			Summary:         summary,
			Candidates:      candidates,
			RoutingStrategy: strategy,
			TraceStickyMode: store.EffectiveTraceStickyMode(match.Route.TraceStickyMode, policy.AccessPolicy),
		}
	}

	// Build a decision based on strategy
	explanation := RouteDecisionExplanation{
		RequestedModel:  requestedModel,
		ActualModel:     mappedModel,
		Matched:         true,
		RouteID:         &match.Route.ID,
		ModelPattern:    match.Route.ModelPattern,
		Summary:         summary,
		Candidates:      candidates,
		RoutingStrategy: strategy,
		TraceStickyMode: store.EffectiveTraceStickyMode(match.Route.TraceStickyMode, policy.AccessPolicy),
	}

	return explanation
}
