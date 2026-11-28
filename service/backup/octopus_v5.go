package backup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/deliciousbuding/metapi-go/service"
)

func IsOctopusV5Payload(raw []byte) bool {
	var top map[string]json.RawMessage
	return json.Unmarshal(raw, &top) == nil && top != nil && bytes.Equal(bytes.TrimSpace(top["version"]), []byte("5")) && len(top["exported_at"]) > 0
}

// ParseOctopusV5 accepts only the published v5 envelope and rejects unknown
// fields in executable configuration sections. Credentials never appear in a
// preview or error.
func ParseOctopusV5(raw []byte) (*OctopusV5Dump, error) {
	if len(raw) > 20<<20 {
		return nil, fmt.Errorf("external backup exceeds 20 MiB")
	}
	if err := checkSourceJSONKeys(raw); err != nil {
		return nil, fmt.Errorf("invalid Octopus v5 backup: %w", err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		return nil, fmt.Errorf("invalid Octopus v5 backup: expected a JSON object")
	}
	if !bytes.Equal(bytes.TrimSpace(top["version"]), []byte("5")) {
		return nil, fmt.Errorf("unsupported Octopus backup version")
	}
	if err := rejectUnknownJSONFields(top, "version", "exported_at", "channels", "channel_keys", "channel_models", "channel_grants", "groups", "group_items", "api_keys", "llm_infos", "settings", "stats_total", "stats_daily", "stats_hourly", "stats_api_key"); err != nil {
		return nil, err
	}
	var d OctopusV5Dump
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("invalid Octopus v5 backup structure")
	}
	if _, _, err := octopusProxyURL(&d); err != nil {
		return nil, err
	}
	// Octopus omits zero-length slices because the v5 dump fields use
	// `omitempty`; absent optional arrays therefore mean an empty collection.
	if d.Channels == nil {
		return nil, fmt.Errorf("invalid Octopus v5 backup: channels must be an array")
	}
	if d.Credentials == nil {
		d.Credentials = []octopusKey{}
	}
	if d.Models == nil {
		d.Models = []octopusModel{}
	}
	if d.Grants == nil {
		d.Grants = []octopusGrant{}
	}
	if d.Groups == nil {
		d.Groups = []octopusGroup{}
	}
	if d.GroupItems == nil {
		d.GroupItems = []octopusItem{}
	}
	if len(d.Channels) == 0 {
		return nil, fmt.Errorf("Octopus v5 backup has no channels")
	}
	for _, rawSection := range []struct {
		name string
		rows []json.RawMessage
	}{
		{"channels", rawRows(top["channels"])}, {"channel_keys", rawRows(top["channel_keys"])}, {"channel_models", rawRows(top["channel_models"])}, {"channel_grants", rawRows(top["channel_grants"])}, {"groups", rawRows(top["groups"])}, {"group_items", rawRows(top["group_items"])},
	} {
		allowed := octopusAllowedFields[rawSection.name]
		for _, row := range rawSection.rows {
			var obj map[string]json.RawMessage
			if json.Unmarshal(row, &obj) != nil {
				return nil, fmt.Errorf("invalid Octopus v5 %s row", rawSection.name)
			}
			if err := rejectUnknownJSONFields(obj, allowed...); err != nil {
				return nil, fmt.Errorf("unsupported field in Octopus v5 %s", rawSection.name)
			}
		}
	}
	if err := validateOctopusV5(&d); err != nil {
		return nil, err
	}
	return &d, nil
}

var octopusAllowedFields = map[string][]string{
	"channels":       {"id", "name", "dialect", "enabled", "base_url", "openai_chat_completion_path", "openai_response_path", "anthropic_message_path", "proxy", "channel_proxy", "custom_header", "param_override", "match_regex", "input_token", "output_token", "input_cost", "output_cost", "wait_time", "request_success", "request_failed"},
	"channel_keys":   {"id", "channel_id", "name", "key", "enabled", "input_token", "output_token", "input_cost", "output_cost", "wait_time", "request_success", "request_failed"},
	"channel_models": {"id", "channel_id", "name", "input_token", "output_token", "input_cost", "output_cost", "wait_time", "request_success", "request_failed"},
	"channel_grants": {"id", "channel_model_id", "channel_key_id", "protocols", "input_token", "output_token", "input_cost", "output_cost", "wait_time", "request_success", "request_failed"},
	"groups":         {"id", "name", "mode", "active_item_id", "relay_config", "items"},
	"group_items":    {"id", "group_id", "channel_grant_id", "priority", "weight", "channel_id", "channel_name", "model_name", "key_name", "protocols", "available"},
}

func rawRows(raw json.RawMessage) []json.RawMessage {
	var rows []json.RawMessage
	_ = json.Unmarshal(raw, &rows)
	return rows
}

func rejectUnknownJSONFields(row map[string]json.RawMessage, allowed ...string) error {
	set := map[string]bool{}
	for _, k := range allowed {
		set[k] = true
	}
	for k := range row {
		if !set[k] {
			return fmt.Errorf("unsupported field")
		}
	}
	return nil
}

func octopusProxyURL(d *OctopusV5Dump) (string, int, error) {
	if d == nil {
		return "", 0, nil
	}
	proxyURL := ""
	imported := 0
	seen := false
	for _, raw := range d.Settings {
		var setting octopusSetting
		if json.Unmarshal(raw, &setting) != nil {
			continue
		}
		if setting.Key != "proxy_url" {
			continue
		}
		var rawSetting map[string]json.RawMessage
		if json.Unmarshal(raw, &rawSetting) == nil {
			for key := range rawSetting {
				if key != "key" && key != "value" {
					return "", imported, fmt.Errorf("Octopus proxy_url setting contains unsupported fields")
				}
			}
		}
		if seen {
			return "", imported, fmt.Errorf("Octopus settings contain duplicate proxy_url entries")
		}
		seen = true
		imported++
		proxyURL = strings.TrimSpace(setting.Value)
		if proxyURL != "" && !validImportProxyURL(proxyURL) {
			return "", imported, fmt.Errorf("Octopus settings contain an invalid proxy_url")
		}
		if proxyURL != "" && service.IsForbiddenSiteTargetURL(proxyURL) {
			return "", imported, fmt.Errorf("Octopus proxy_url targets a forbidden metadata or link-local address")
		}
	}
	used := false
	for _, channel := range d.Channels {
		if channel.Proxy && strings.TrimSpace(channel.ChannelProxy) == "" {
			used = true
			break
		}
	}
	if imported > 0 && (proxyURL == "" || !used) {
		imported = 0
	}
	return proxyURL, imported, nil
}
