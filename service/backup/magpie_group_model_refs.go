package backup

import (
	"strings"
)

func resolveMagpieMember(ref string, aliases map[string]string, models map[string]map[string]bool) (string, string, string, bool) {
	ref = strings.TrimSpace(ref)
	if _, _, ok := strings.Cut(ref, "/"); !ok {
		return "", "", "", false
	}
	base, effort := trimMagpieEffort(ref)
	for _, candidate := range []string{ref, base} {
		providerID, model, ok := strings.Cut(candidate, "/")
		if !ok {
			continue
		}
		if mapped := aliases[strings.ToLower(providerID)]; mapped != "" {
			providerID = mapped
		}
		if models[providerID][model] {
			if candidate == ref && effort != "" {
				effort = ""
			}
			return providerID, model, effort, true
		}
	}
	return "", "", "", false
}

var magpieEfforts = map[string]bool{"none": true, "minimal": true, "low": true, "medium": true, "high": true, "xhigh": true, "max": true}

func trimMagpieEffort(ref string) (string, string) {
	index := strings.LastIndex(ref, ":")
	if index <= 0 {
		return ref, ""
	}
	effort := strings.ToLower(ref[index+1:])
	if !magpieEfforts[effort] {
		return ref, ""
	}
	return ref[:index], effort
}

func magpieProviderAliases(src *MagpieSource) map[string]string {
	aliases := map[string]string{}
	for _, provider := range src.Providers {
		aliases[provider.ID] = provider.ID
	}
	for _, provider := range src.Providers {
		for _, alias := range provider.Was {
			alias = strings.ToLower(strings.TrimSpace(alias))
			if alias != "" {
				aliases[alias] = provider.ID
			}
		}
	}
	return aliases
}

// magpieGroupReferencedModels collects every "provider/model" a routing group
// names explicitly. Magpie serves those models even when the provider left
// them out of its exposed Models list (an unlisted provider serves only
// through its groups), so dropping them would silently empty the group.
func magpieGroupReferencedModels(src *MagpieSource, aliases map[string]string) map[string][]string {
	known := make(map[string]string, len(src.Providers))
	for _, provider := range src.Providers {
		known[provider.ID] = provider.ID
		lower := strings.ToLower(provider.ID)
		if _, exists := known[lower]; !exists {
			known[lower] = provider.ID
		}
	}
	referenced := map[string]map[string]bool{}
	add := func(ref string) {
		ref = strings.TrimSpace(ref)
		if ref == "" || strings.HasPrefix(ref, "group/") {
			return
		}
		base, _ := trimMagpieEffort(ref)
		providerID, model, ok := strings.Cut(base, "/")
		if !ok {
			return
		}
		providerID, model = strings.TrimSpace(providerID), strings.TrimSpace(model)
		if providerID == "" || model == "" {
			return
		}
		if mapped := aliases[strings.ToLower(providerID)]; mapped != "" {
			providerID = mapped
		}
		canonical, exists := known[providerID]
		if !exists {
			canonical, exists = known[strings.ToLower(providerID)]
		}
		if !exists {
			return
		}
		if referenced[canonical] == nil {
			referenced[canonical] = map[string]bool{}
		}
		referenced[canonical][model] = true
	}
	for _, group := range src.Groups {
		if group.Hidden {
			continue
		}
		for _, member := range group.Members {
			add(member)
		}
		for _, member := range group.Off {
			add(member)
		}
		add(group.Pick)
	}
	models := make(map[string][]string, len(referenced))
	for providerID, set := range referenced {
		models[providerID] = sortedStringKeys(set)
	}
	return models
}
