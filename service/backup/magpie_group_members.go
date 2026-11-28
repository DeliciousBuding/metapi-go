package backup

import (
	"errors"
	"regexp"
	"strings"
)

type magpieResolvedMember struct {
	ProviderID string
	Model      string
	Ref        string
}

func magpieGroupMembers(group MagpieSourceGroup, groups map[string]MagpieSourceGroup, aliases map[string]string, models map[string]map[string]bool, visiting map[string]bool) ([]magpieResolvedMember, []string) {
	var out []magpieResolvedMember
	var residuals []string
	seen := map[string]bool{}
	off := map[string]bool{}
	for _, member := range group.Off {
		if providerID, model, _, ok := resolveMagpieMember(member, aliases, models); ok {
			off[providerID+"/"+model] = true
		}
	}
	var add func(ref string) bool = func(ref string) bool {
		ref = strings.TrimSpace(ref)
		if groupID, ok := strings.CutPrefix(ref, "group/"); ok {
			nested, exists := groups[groupID]
			if !exists || visiting[groupID] || nested.Hidden || nested.Disabled {
				residuals = append(residuals, "nested_group_not_imported")
				return false
			}
			visiting[groupID] = true
			nestedMembers, nestedResiduals := magpieGroupMembers(nested, groups, aliases, models, visiting)
			delete(visiting, groupID)
			residuals = append(residuals, nestedResiduals...)
			residuals = append(residuals, "nested_group_flattened")
			for _, member := range nestedMembers {
				if !seen[member.Ref] {
					seen[member.Ref] = true
					out = append(out, member)
				}
			}
			return len(nestedMembers) > 0
		}
		providerID, model, effort, ok := resolveMagpieMember(ref, aliases, models)
		if !ok {
			residuals = append(residuals, "group_member_not_servable")
			return false
		}
		if effort != "" {
			residuals = append(residuals, "group_member_effort_not_imported")
			ref = providerID + "/" + model
		}
		if off[providerID+"/"+model] {
			residuals = append(residuals, "disabled_group_members_omitted")
			return false
		}
		if seen[ref] {
			residuals = append(residuals, "duplicate_group_member_ignored")
			return false
		}
		seen[ref] = true
		out = append(out, magpieResolvedMember{ProviderID: providerID, Model: model, Ref: ref})
		return true
	}
	for _, member := range group.Members {
		add(member)
	}
	if len(group.Match) > 0 {
		var patterns []*regexp.Regexp
		for _, pattern := range group.Match {
			if re, err := compileMagpiePattern(pattern); err == nil {
				patterns = append(patterns, re)
			} else {
				residuals = append(residuals, "group_match_pattern_invalid")
			}
		}
		for _, providerID := range sortedStringKeys(models) {
			for _, model := range sortedStringKeys(models[providerID]) {
				id := providerID + "/" + model
				for _, pattern := range patterns {
					if pattern.MatchString(id) {
						add(id)
						break
					}
				}
			}
		}
	}
	return out, residuals
}

func compileMagpiePattern(pattern string) (*regexp.Regexp, error) {
	pattern = strings.TrimSpace(pattern)
	if re, ok := strings.CutPrefix(pattern, "re:"); ok {
		if strings.TrimSpace(re) == "" {
			return nil, errors.New("empty regex")
		}
		return regexp.Compile("^(?:" + re + ")$")
	}
	parts := strings.Split(pattern, "*")
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	return regexp.Compile("(?i)^" + strings.Join(parts, ".*") + "$")
}

func magpieGlobMatch(pattern, value string) bool {
	re, err := compileMagpiePattern(pattern)
	return err == nil && re.MatchString(value)
}
