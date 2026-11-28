package backup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/deliciousbuding/metapi-go/internal/httpclient"
	"github.com/deliciousbuding/metapi-go/store"
)

func PreviewOctopusV5(db *store.DB, raw []byte, originKey string) (*OctopusV5Preview, error) {
	d, err := ParseOctopusV5(raw)
	if err != nil {
		return nil, PreviewInputError{err}
	}
	if err := validateOriginKey(originKey); err != nil {
		return nil, PreviewInputError{err}
	}
	sections := map[string]int{"channels": len(d.Channels), "channelKeys": len(d.Credentials), "channelModels": len(d.Models), "channelGrants": len(d.Grants), "groups": len(d.Groups), "groupItems": len(d.GroupItems), "statsTotal": len(d.StatsTotal), "statsDaily": len(d.StatsDaily), "statsHourly": len(d.StatsHourly), "statsAPIKey": len(d.StatsAPIKey)}
	for _, channel := range d.Channels {
		if channel.OctopusStats.nonZero() {
			sections["channelStats"]++
		}
	}
	for _, key := range d.Credentials {
		if key.OctopusStats.nonZero() {
			sections["channelKeyStats"]++
		}
	}
	for _, model := range d.Models {
		if model.OctopusStats.nonZero() {
			sections["channelModelStats"]++
		}
	}
	for _, grant := range d.Grants {
		if grant.OctopusStats.nonZero() {
			sections["channelGrantStats"]++
		}
	}
	sections["statsRecords"] = sections["channelStats"] + sections["channelKeyStats"] + sections["channelModelStats"] + sections["channelGrantStats"] + len(d.StatsTotal) + len(d.StatsDaily) + len(d.StatsHourly) + len(d.StatsAPIKey)
	unsupported := unsupportedOctopusV5Sections(d)
	blocking := []string{}
	for _, channel := range d.Channels {
		if channelHasClientHeaderTemplate(channel.CustomHeader) {
			blocking = append(blocking, "clientHeaderTemplates")
			break
		}
		if channel.Proxy && strings.TrimSpace(channel.ChannelProxy) == "" {
			globalProxy, _, _ := octopusProxyURL(d)
			if globalProxy == "" {
				blocking = append(blocking, "channelProxyUnavailable")
				break
			}
		}
	}
	for _, group := range d.Groups {
		if groupRelayConfigBlocking(group.RelayConfig) {
			blocking = append(blocking, "groupRelayConfig")
			break
		}
	}
	adaptations := []string{}
	for _, group := range d.Groups {
		if groupRelayConfigNeedsAdaptation(group.RelayConfig) {
			adaptations = append(adaptations, "groupRelayConfigDefaults")
			break
		}
	}
	preview := &OctopusV5Preview{Source: OctopusV5Origin, OriginKey: originKey, Sections: sections, NotImported: unsupported, Adaptations: adaptations, Blocking: blocking}
	if err := addOctopusRemovalPreview(db, d, originKey, preview); err != nil {
		return nil, fmt.Errorf("failed to compare imported source snapshot")
	}
	return preview, nil
}

func unsupportedOctopusV5Sections(d *OctopusV5Dump) map[string]int {
	unsupported := map[string]int{}
	_, importedSettings, _ := octopusProxyURL(d)
	for name, count := range map[string]int{"apiKeys": len(d.APIKeys), "llmInfos": len(d.LLMInfos), "settings": len(d.Settings) - importedSettings} {
		if count > 0 {
			unsupported[name] = count
		}
	}
	return unsupported
}

func groupRelayConfigBlocking(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	return len(raw) > 0 && !bytes.Equal(raw, []byte("null")) && !bytes.Equal(raw, []byte("{}")) && !groupRelayConfigNeedsAdaptation(raw)
}

func groupRelayConfigNeedsAdaptation(raw json.RawMessage) bool {
	var values map[string]json.RawMessage
	if json.Unmarshal(raw, &values) != nil || len(values) != 6 {
		return false
	}
	expected := map[string]int64{
		"member_max_attempts":                        2,
		"member_retry_interval_seconds":              3,
		"member_non_stream_response_timeout_seconds": 120,
		"member_stream_first_event_timeout_seconds":  30,
		"member_cooldown_seconds":                    60,
		"member_affinity_seconds":                    300,
	}
	for name, want := range expected {
		value, ok := values[name]
		if !ok {
			return false
		}
		var got int64
		if json.Unmarshal(value, &got) != nil || got != want {
			return false
		}
	}
	return true
}

func channelHasClientHeaderTemplate(raw json.RawMessage) bool {
	var headers []importHeader
	if json.Unmarshal(raw, &headers) != nil {
		return false
	}
	for _, header := range headers {
		if _, ok := httpclient.ExpandClientHeaderTemplate(header.Value, nil); !ok {
			return true
		}
	}
	return false
}
