package backup

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/deliciousbuding/metapi-go/routing"
	"github.com/deliciousbuding/metapi-go/service"
)

func validateOctopusV5(d *OctopusV5Dump) error {
	channels := map[int64]octopusChannel{}
	keys := map[int64]octopusKey{}
	models := map[int64]octopusModel{}
	grants := map[int64]bool{}
	groups := map[int64]octopusGroup{}
	for _, c := range d.Channels {
		if c.ID <= 0 || c.Name == "" || c.Dialect != "generic" || strings.TrimSpace(c.BaseURL) == "" {
			return fmt.Errorf("Octopus channels contain an unsupported dialect or invalid identity/configuration")
		}
		if !safeDirectEndpointPath(c.ChatPath) || !safeDirectEndpointPath(c.ResponsesPath) || !safeDirectEndpointPath(c.AnthropicPath) {
			return fmt.Errorf("Octopus channel contains an invalid protocol endpoint path")
		}
		if len(c.CustomHeader) > 0 && string(c.CustomHeader) != "null" {
			var headers []importHeader
			if json.Unmarshal(c.CustomHeader, &headers) != nil {
				return fmt.Errorf("Octopus channel contains invalid custom headers")
			}
		}
		if _, ok := channels[c.ID]; ok {
			return fmt.Errorf("Octopus channels contain a duplicate id")
		}
		u, e := url.Parse(c.BaseURL)
		if e != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.User != nil || u.Fragment != "" {
			return fmt.Errorf("Octopus channel contains an invalid base URL")
		}
		if c.ParamOverride != "" && !validParamOverride(c.ParamOverride) {
			return fmt.Errorf("Octopus channel has invalid parameter overrides")
		}
		if c.Proxy && strings.TrimSpace(c.ChannelProxy) != "" && !validImportProxyURL(c.ChannelProxy) {
			return fmt.Errorf("Octopus channel contains an invalid proxy URL")
		}
		if c.Proxy && service.IsForbiddenSiteTargetURL(c.ChannelProxy) {
			return fmt.Errorf("Octopus channel proxy URL targets a forbidden metadata or link-local address")
		}
		if service.IsForbiddenSiteTargetURL(c.BaseURL) {
			return fmt.Errorf("Octopus channel base URL targets a forbidden metadata or link-local address")
		}
		channels[c.ID] = c
	}
	for _, k := range d.Credentials {
		if k.ID <= 0 || channels[k.ChannelID].ID == 0 || k.Name == "" || k.Key == "" {
			return fmt.Errorf("Octopus channel_keys contain an invalid id, name or channel reference")
		}
		if _, ok := keys[k.ID]; ok {
			return fmt.Errorf("Octopus channel_keys contain a duplicate id")
		}
		keys[k.ID] = k
	}
	for _, m := range d.Models {
		if m.ID <= 0 || channels[m.ChannelID].ID == 0 || m.Name == "" {
			return fmt.Errorf("Octopus channel_models contain an invalid id, name or channel reference")
		}
		if _, ok := models[m.ID]; ok {
			return fmt.Errorf("Octopus channel_models contain a duplicate id")
		}
		models[m.ID] = m
	}
	for _, g := range d.Grants {
		m, mok := models[g.ChannelModelID]
		k, kok := keys[g.ChannelKeyID]
		if g.ID <= 0 || !mok || !kok || m.ChannelID != k.ChannelID || g.Protocols <= 0 || g.Protocols&^14 != 0 {
			return fmt.Errorf("Octopus channel_grants contain an invalid model/key/protocol relationship")
		}
		if grants[g.ID] {
			return fmt.Errorf("Octopus channel_grants contain a duplicate id")
		}
		grants[g.ID] = true
	}
	for _, g := range d.Groups {
		if g.ID <= 0 || g.Name == "" || (g.Mode != "manual" && g.Mode != "failover") {
			return fmt.Errorf("Octopus groups contain an unsupported mode or invalid identity")
		}
		if !routing.IsExactRouteModelPattern(g.Name) {
			return fmt.Errorf("Octopus group name contains model-pattern syntax and cannot be imported as an exact route")
		}
		if groups[g.ID].ID != 0 {
			return fmt.Errorf("Octopus groups contain a duplicate id")
		}
		groups[g.ID] = g
	}
	itemGroups := map[int64]int64{}
	for _, i := range d.GroupItems {
		if i.ID <= 0 || groups[i.GroupID].ID == 0 || !grants[i.GrantID] || i.Priority < 0 || i.Weight < 0 || i.ChannelID != 0 || i.ChannelName != "" || i.ModelName != "" || i.KeyName != "" || i.Protocols != 0 || i.Available {
			return fmt.Errorf("Octopus group_items contain an invalid group/grant relationship")
		}
		if itemGroups[i.ID] != 0 {
			return fmt.Errorf("Octopus group_items contain a duplicate id")
		}
		itemGroups[i.ID] = i.GroupID
	}
	for _, g := range d.Groups {
		if g.ActiveItemID != 0 && itemGroups[g.ActiveItemID] != g.ID {
			return fmt.Errorf("Octopus groups reference a missing active item or an item from another group")
		}
	}
	return nil
}
