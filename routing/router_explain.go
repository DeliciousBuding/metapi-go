package routing

import (
	"context"
	"fmt"
	"time"
)

// ExplainSelection returns a decision explanation for the requested model.
func (tr *TokenRouter) ExplainSelection(ctx context.Context, requestedModel string, excludeChannelIDs []int64, policy DownstreamRoutingPolicy) (decision RouteDecisionExplanation, err error) {
	defer func() { setExplanationContext(&decision, policy) }()
	if err := EnsureSiteRuntimeHealthStateLoaded(); err != nil {
		return RouteDecisionExplanation{}, err
	}
	if !IsModelAllowedByDownstreamPolicy(requestedModel, policy) {
		return RouteDecisionExplanation{RequestedModel: requestedModel, Matched: false}, nil
	}
	requestedModel = policy.AccessPolicy.MapModel(requestedModel)
	match, err := tr.selector.findRoute(ctx, requestedModel, policy)
	return explainSelectionFromMatch(tr.selector, match, requestedModel, excludeChannelIDs, policy, tr.configuredMaxSec), err
}

// ExplainSelectionForRoute returns a decision explanation for a specific route.
func (tr *TokenRouter) ExplainSelectionForRoute(ctx context.Context, routeID int64, requestedModel string, excludeChannelIDs []int64, policy DownstreamRoutingPolicy) (decision RouteDecisionExplanation, err error) {
	defer func() { setExplanationContext(&decision, policy) }()
	if policy.UserRouteIDs != nil && !IsModelAllowedByDownstreamPolicy(requestedModel, policy) {
		return RouteDecisionExplanation{RequestedModel: requestedModel, Matched: false}, nil
	}
	if err := EnsureSiteRuntimeHealthStateLoaded(); err != nil {
		return RouteDecisionExplanation{}, err
	}

	match, err := tr.findRouteByID(ctx, routeID, policy)
	if err != nil || match == nil {
		if err != nil {
			return RouteDecisionExplanation{}, err
		}
		return RouteDecisionExplanation{RequestedModel: requestedModel, ActualModel: requestedModel, Matched: false, Summary: []string{"未匹配到路由"}}, nil
	}
	return explainSelectionFromMatch(tr.selector, match, requestedModel, excludeChannelIDs, policy, tr.configuredMaxSec), nil
}

// ExplainSelectionRouteWide returns a decision explanation for a route-wide view.
func (tr *TokenRouter) ExplainSelectionRouteWide(ctx context.Context, routeID int64, policy DownstreamRoutingPolicy) (decision RouteDecisionExplanation, err error) {
	defer func() {
		setExplanationContext(&decision, policy)
		decision.NotEvaluated = append(decision.NotEvaluated, "concreteModel")
		for i := range decision.Candidates {
			candidate := &decision.Candidates[i]
			filtered := make([]CandidateBlocker, 0, len(candidate.Blockers))
			for _, blocker := range candidate.Blockers {
				if blocker.Code != "source_model_mismatch" {
					filtered = append(filtered, blocker)
				}
			}
			candidate.Blockers = filtered
			candidate.Eligible = false
			candidate.Eligibility = "notEvaluated"
			candidate.Reason = "具体请求模型未指定，候选资格未完整评估"
			if len(filtered) > 0 {
				candidate.Eligibility = "blocked"
				reasons := make([]string, 0, len(filtered))
				for _, blocker := range filtered {
					reasons = append(reasons, blocker.Message)
				}
				candidate.Reason = formatReasons(reasons)
			}
			if candidate.CandidateRef.Kind != "direct" {
				candidate.ActualModel = ""
			}
			for j := range candidate.OAuthMembers {
				if candidate.OAuthMembers[j].Eligibility == "eligible" {
					candidate.OAuthMembers[j].Eligibility = "notEvaluated"
				}
			}
		}
	}()
	if err := EnsureSiteRuntimeHealthStateLoaded(); err != nil {
		return RouteDecisionExplanation{}, err
	}

	match, err := tr.findRouteByID(ctx, routeID, policy)
	if err != nil || match == nil {
		if err != nil {
			return RouteDecisionExplanation{}, err
		}
		return RouteDecisionExplanation{RequestedModel: fmt.Sprintf("route:%d", routeID), ActualModel: fmt.Sprintf("route:%d", routeID), Matched: false, Summary: []string{"未匹配到路由"}}, nil
	}

	fallbackRequestedModel := match.Route.ModelPattern
	if fallbackRequestedModel == "" {
		fallbackRequestedModel = fmt.Sprintf("route:%d", routeID)
	}
	return explainSelectionFromMatch(tr.selector, match, fallbackRequestedModel, nil, policy, tr.configuredMaxSec), nil
}

func setExplanationContext(decision *RouteDecisionExplanation, policy DownstreamRoutingPolicy) {
	decision.CheckedAt = time.Now().UTC().Format(time.RFC3339Nano)
	decision.RequiredUpstreamProtocol = policy.RequiredUpstreamProtocol
	decision.AllowUpstreamProtocolConversion = policy.AllowUpstreamProtocolConversion
	// This preview evaluates candidate filters, not admission, request-size
	// limits, strategy selection/leases, or the upstream's actual response.
	decision.NotEvaluated = []string{"downstreamAdmission", "requestContextLength", "strategySelection", "upstreamAvailability"}
	for _, candidate := range decision.Candidates {
		if candidate.StreamContextRequired {
			decision.NotEvaluated = append(decision.NotEvaluated, "stream")
			break
		}
	}
	if policy.RequiredUpstreamProtocol == 0 {
		decision.NotEvaluated = append(decision.NotEvaluated, "protocol")
	}
	if policy.AssociationRequest == nil {
		for _, candidate := range decision.Candidates {
			if candidate.AssociationContextRequired {
				decision.NotEvaluated = append(decision.NotEvaluated, "associationConditions")
				break
			}
		}
	}
}

func (tr *TokenRouter) findRouteByID(ctx context.Context, routeID int64, policy DownstreamRoutingPolicy) (*RouteMatch, error) {
	if !userRouteAllowed(routeID, policy) {
		return nil, nil
	}
	if len(policy.AllowedRouteIDs) > 0 {
		found := false
		for _, id := range policy.AllowedRouteIDs {
			if id == routeID {
				found = true
				break
			}
		}
		if !found {
			return nil, nil
		}
	}

	routes, err := tr.db.LoadEnabledRoutes(ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range routes {
		if r.ID == routeID {
			return tr.selector.loadRouteMatch(ctx, r)
		}
	}
	return nil, nil
}
