package routing

import (
	"fmt"

	"github.com/deliciousbuding/metapi-go/store"
)

func explainRouteUnitMembers(selector *ChannelSelector, row RouteChannelCandidate, nowISO string, policy DownstreamRoutingPolicy) []RouteDecisionOAuthMember {
	members := make([]RouteDecisionOAuthMember, 0, len(row.RouteUnitMembers))
	for _, member := range row.RouteUnitMembers {
		blockers := routeUnitMemberBlockers(member, nowISO)
		if blocker := selector.routeUnitMemberPolicyBlocker(row, member, policy); blocker.Code != "" {
			blockers = append(blockers, blocker)
		}
		eligibility := "eligible"
		if policy.RequiredUpstreamProtocol == 0 {
			eligibility = "notEvaluated"
		}
		if len(blockers) > 0 {
			eligibility = "blocked"
		}
		members = append(members, RouteDecisionOAuthMember{
			MemberID: member.Member.ID, AccountID: member.Account.ID, SiteID: member.Site.ID,
			Username: formatUsername(member.Account.Username, member.Account.ID), SiteName: formatSiteName(member.Site.Name),
			Eligibility: eligibility, Blockers: blockers, CooldownUntil: member.Member.CooldownUntil,
		})
	}
	return members
}

func setCandidateIdentity(candidate *RouteDecisionCandidate, row RouteChannelCandidate, requestedModel string, displayName *string, mappedModel string) {
	if direct := row.Direct; direct != nil {
		candidate.CandidateRef = RouteDecisionCandidateRef{Kind: "direct", ID: direct.ItemID, GroupID: direct.GroupID,
			ChannelID: direct.ChannelID, GrantID: direct.GrantID, CredentialID: direct.CredentialID}
		candidate.Label = direct.ChannelName + " · " + direct.CredentialName
		candidate.Username = ""
		candidate.SiteName = direct.ChannelName
		candidate.TokenName = direct.CredentialName
		candidate.SourceModel = direct.ModelName
		candidate.ActualModel = direct.ModelName
		return
	}
	if IsOAuthRouteUnitCandidate(row) {
		unitID := int64(0)
		if row.RouteUnit != nil {
			unitID = row.RouteUnit.ID
		} else if row.Channel.OAuthRouteUnitID != nil {
			unitID = *row.Channel.OAuthRouteUnitID
		}
		candidate.CandidateRef = RouteDecisionCandidateRef{Kind: "oauth_unit", ID: unitID, ChannelID: row.Channel.ID}
		candidate.Label = "OAuth"
		if row.RouteUnit != nil {
			candidate.Label = row.RouteUnit.Name
		}
		candidate.Username, candidate.SiteName, candidate.TokenName = "", "", ""
		candidate.AccountID = 0
		// Member selection is deliberately not performed, so its model is unknown.
		return
	}
	candidate.CandidateRef = RouteDecisionCandidateRef{Kind: "account", ID: row.Channel.ID, AccountID: row.Account.ID,
		SiteID: row.Site.ID, TokenID: row.Channel.TokenID}
	candidate.Label = candidate.SiteName + " · " + candidate.Username
	if row.Channel.SourceModel != nil {
		candidate.SourceModel = *row.Channel.SourceModel
	}
	candidate.ActualModel = ResolveActualModelForSelectedChannel(requestedModel, displayName, mappedModel, row.Channel.SourceModel, row.Channel.AccountID)
}

func formatUsername(username *string, accountID int64) string {
	if username != nil && *username != "" {
		return *username
	}
	return fmt.Sprintf("account-%d", accountID)
}

func formatSiteName(name string) string {
	if name == "" {
		return "unknown"
	}
	return name
}

func getTokenName(token *store.AccountToken) string {
	if token == nil {
		return "default"
	}
	return token.Name
}

func formatReasons(reasons []string) string {
	if len(reasons) == 0 {
		return "可用"
	}
	result := ""
	for i, r := range reasons {
		if i > 0 {
			result += "、"
		}
		result += r
	}
	return result
}
