package backup

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"testing"
)

// Source order is presentation only. Remapping it must preserve the identities
// of the grants and members referenced by local configuration.
func TestPropertyAxonHubReimportPreservesMembers(t *testing.T) {
	for _, seed := range []int64{1563, 1583, 1628} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			rng := rand.New(rand.NewSource(seed))
			db := openAxonHubTestDB(t)
			const origin = "property-fixture"
			var channels, models []map[string]any
			members := 0
			for i := range 2 + rng.Intn(3) {
				id := 11*i + 3
				channels = append(channels, map[string]any{"id": id, "type": "openai", "name": fmt.Sprintf("fixture-%d", id), "base_url": "https://fixture.invalid", "credentials": map[string]any{"apiKey": fmt.Sprintf("synthetic-%d", id)}, "supported_models": []string{"shared"}})
			}
			modelCount := 2 + rng.Intn(3)
			for i := 0; i < modelCount; i++ {
				var edges []map[string]any
				for _, j := range rng.Perm(len(channels))[:1+rng.Intn(len(channels))] {
					edges = append(edges, map[string]any{"type": "channel_model", "priority": rng.Intn(100), "channelModel": map[string]any{"channelId": channels[j]["id"], "modelId": "shared"}, "when": map[string]any{"enabled": true}})
				}
				members += len(edges)
				models = append(models, map[string]any{"id": i + 1, "model_id": fmt.Sprintf("public-%d", i), "type": "chat", "settings": map[string]any{"associations": edges}})
			}
			encode := func() []byte {
				t.Helper()
				raw, err := json.Marshal(map[string]any{"version": "1.4", "channels": channels, "models": models})
				if err != nil {
					t.Fatal(err)
				}
				return raw
			}
			type member struct{ ID, GroupID, GrantID, Priority int64 }
			snapshot := func() []member {
				t.Helper()
				var rows []member
				if err := db.Select(&rows, `SELECT id,group_id AS groupid,grant_id AS grantid,priority FROM upstream_group_items ORDER BY id`); err != nil {
					t.Fatal(err)
				}
				if len(rows) != members {
					t.Fatalf("got %d members, want %d", len(rows), members)
				}
				return rows
			}
			if _, err := ImportAxonHubV14(db, encode(), origin, false); err != nil {
				t.Fatal(err)
			}
			want := snapshot()
			rng.Shuffle(len(channels), func(i, j int) { channels[i], channels[j] = channels[j], channels[i] })
			rng.Shuffle(len(models), func(i, j int) { models[i], models[j] = models[j], models[i] })
			if _, err := ImportAxonHubV14(db, encode(), origin, false); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(want, snapshot()) {
				t.Fatal("reordering sources changed member identity or priority")
			}
			// An unknown guard on every association of a previously imported model
			// would remove its route. Without replacement confirmation the graph stays intact.
			for _, edge := range models[0]["settings"].(map[string]any)["associations"].([]map[string]any) {
				edge["when"] = map[string]any{"enabled": rng.Intn(2) == 0, fmt.Sprintf("future%x", rng.Uint32()): true}
			}
			if _, err := ImportAxonHubV14(db, encode(), origin, false); !errors.Is(err, ErrAxonHubReplacementRequired) {
				t.Fatalf("unknown guard: %v", err)
			}
			if !reflect.DeepEqual(want, snapshot()) {
				t.Fatal("unconfirmed replacement changed graph")
			}
		})
	}
}
