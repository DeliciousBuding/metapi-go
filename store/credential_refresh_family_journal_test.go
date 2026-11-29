package store

import (
	"encoding/json"
	"maps"
	"math"
	"math/rand"
	"reflect"
	"strings"
	"testing"
)

const familyTable = "credential_refresh_families"
const aliasTable = "credential_refresh_aliases"

func freshJournalRows() (map[string]any, map[string]any) {
	fp := strings.Repeat("a", 64)
	family := map[string]any{
		"id": fp, "current_fingerprint": fp, "provider": `["fixture","client"]`,
		"generation": float64(0), "state": "active", "attempt_id": "", "result_scope": "", "result_id": float64(0),
	}
	alias := map[string]any{"fingerprint": fp, "family_id": fp, "generation": float64(0), "retired": float64(0)}
	return family, alias
}

func TestPropertyRefreshJournalRows(t *testing.T) {
	for _, dialect := range []string{DialectSQLite, DialectPostgres} {
		t.Run(dialect, func(t *testing.T) {
			db := migrationTestDB(t, dialect)
			rng := rand.New(rand.NewSource(9))
			for step := 0; step < *familySteps; step++ {
				family, a := freshJournalRows()
				gen := float64(rng.Intn(4))
				family["generation"] = gen
				a["generation"] = gen
				if gen > 0 {
					family["result_id"] = float64(step + 1)
					family["result_scope"] = []string{"account", "direct"}[rng.Intn(2)]
				}
				state := []string{"active", "refreshing", "uncertain"}[rng.Intn(3)]
				family["state"] = state
				if state != "active" || gen > 0 && rng.Intn(2) == 0 {
					family["attempt_id"] = strings.Repeat("0", 32)
				}
				a["retired"] = float64(rng.Intn(2))
				if err := NormalizeCredentialRefreshJournalRow(familyTable, family); err != nil {
					t.Fatal(err)
				}
				if err := NormalizeCredentialRefreshJournalRow(aliasTable, a); err != nil {
					t.Fatal(err)
				}
				tx, err := db.BeginTxx(t.Context(), nil)
				if err != nil {
					t.Fatal(err)
				}
				_, err = tx.Exec(`INSERT INTO credential_refresh_families(id,current_fingerprint,provider,generation,state,attempt_id,result_scope,result_id) VALUES(?,?,?,?,?,?,?,?)`, family["id"], family["current_fingerprint"], family["provider"], family["generation"], state, family["attempt_id"], family["result_scope"], family["result_id"])
				if err == nil {
					_, err = tx.Exec(`INSERT INTO credential_refresh_aliases(fingerprint,family_id,generation,retired) VALUES(?,?,?,?)`, a["fingerprint"], a["family_id"], a["generation"], a["retired"])
				}
				_ = tx.Rollback()
				if err != nil {
					t.Fatalf("step %d normalized row rejected by %s: %v", step, dialect, err)
				}
			}
		})
	}
	for _, bad := range []any{nil, true, "0", math.NaN(), math.Inf(1), math.Inf(-1), -1.0, 0.5, math.Exp2(53), map[string]any{}, []any{}} {
		family, a := freshJournalRows()
		family["result_id"] = bad
		a["generation"] = bad
		if NormalizeCredentialRefreshJournalRow(familyTable, family) == nil || NormalizeCredentialRefreshJournalRow(aliasTable, a) == nil {
			t.Fatalf("accepted invalid integer %#v", bad)
		}
	}
	family, a := freshJournalRows()
	family["current_fingerprint"] = strings.Repeat("b", 64)
	a["fingerprint"] = family["current_fingerprint"]
	if NormalizeCredentialRefreshJournalRow(familyTable, family) == nil || NormalizeCredentialRefreshJournalRow(aliasTable, a) == nil {
		t.Fatal("generation zero with a rotated fingerprint accepted")
	}
	for _, patch := range []map[string]any{
		{"state": "unknown"}, {"state": "refreshing", "attempt_id": ""}, {"state": "uncertain", "attempt_id": true},
		{"generation": float64(1)}, {"result_id": float64(1)}, {"result_scope": "direct"},
		{"attempt_id": strings.Repeat("1", 32)}, {"provider": `["fixture"]`}, {"id": strings.Repeat("A", 64)},
	} {
		row, _ := freshJournalRows()
		maps.Copy(row, patch)
		if NormalizeCredentialRefreshJournalRow(familyTable, row) == nil {
			t.Fatalf("accepted inconsistent family fields: %v", patch)
		}
	}
}

func FuzzRefreshJournalRow(f *testing.F) {
	for _, s := range []string{`{"attempt_id":"bad"}`, `{"retired":1}`, `{"generation":1,"result_scope":"direct","result_id":3}`, `{"generation":0.5}`, `{"provider":[]}`, `null`, `{"state":"uncertain"}`} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data string) {
		if len(data) > 4096 {
			t.Skip()
		}
		family, a := freshJournalRows()
		for _, pair := range []struct {
			table string
			row   map[string]any
		}{{familyTable, family}, {aliasTable, a}} {
			row := pair.row
			if json.Unmarshal([]byte(data), &row) != nil {
				continue
			}
			err := NormalizeCredentialRefreshJournalRow(pair.table, row)
			if err != nil {
				continue
			}
			gen, ok := row["generation"].(float64)
			if !ok || gen < 0 || gen >= 1<<53 || gen != math.Trunc(gen) {
				t.Fatal("accepted invalid generation")
			}
			if pair.table == aliasTable {
				if _, ok := row["retired"].(bool); !ok {
					t.Fatal("alias did not normalize to bool")
				}
			} else {
				id, ok := row["result_id"].(float64)
				if !ok || id < 0 || id >= 1<<53 || id != math.Trunc(id) || (gen == 0) != (id == 0) {
					t.Fatal("accepted invalid publication result")
				}
			}
			normalized := maps.Clone(row)
			if NormalizeCredentialRefreshJournalRow(pair.table, row) != nil || !reflect.DeepEqual(row, normalized) {
				t.Fatal("normalization not idempotent")
			}
		}
	})
}
