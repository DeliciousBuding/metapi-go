package store

import (
	"errors"
	"flag"
	"fmt"
	"math/rand"
	"testing"
)

var familySteps = flag.Int("property.steps", 64, "number of seeded credential family transitions")

func TestPropertyCredentialRefreshFamily(t *testing.T) {
	for _, dialect := range []string{DialectSQLite, DialectPostgres} {
		t.Run(dialect, func(t *testing.T) { checkRefreshFamily(t, migrationTestDB(t, dialect)) })
	}
}

func checkRefreshFamily(t *testing.T, db *DB) {
	ctx := t.Context()
	rng := rand.New(rand.NewSource(8))
	const provider = `["fixture","client"]`
	root := OAuthRefreshFingerprint(provider, "initial")
	current, state := root, "active"
	var generation int64
	type alias struct {
		Fingerprint string
		Generation  int64
		Retired     bool
	}
	aliases := map[string]alias{root: {Fingerprint: root}}
	keys := []string{root}
	for step := 0; step < *familySteps; step++ {
		input := current
		if rng.Intn(4) == 0 {
			input = keys[rng.Intn(len(keys))]
		}
		mode := CredentialRefreshConsumable
		if rng.Intn(2) == 0 {
			mode = CredentialRefreshReusable
		}
		f, err := AcquireCredentialRefreshFamily(ctx, db, provider, input, mode)
		if state != "active" && (mode == CredentialRefreshConsumable || input != current) {
			if !errors.Is(err, ErrRefreshUncertain) {
				t.Fatalf("step %d acquire=%v want uncertain", step, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		state = "active"
		if f.ID != root || f.State != state || f.Generation != generation || f.CurrentFingerprint != current || f.Retired != aliases[input].Retired {
			t.Fatalf("step %d acquired wrong family state", step)
		}
		if input != current {
			if !errors.Is(f.Begin(ctx), ErrRefreshFamilyChanged) {
				t.Fatalf("step %d retired input began a refresh", step)
			}
		} else {
			if err := f.Begin(ctx); err != nil {
				t.Fatal(err)
			}
			if !errors.Is(f.Begin(ctx), ErrRefreshFamilyChanged) {
				t.Fatal("began twice")
			}
			state = "refreshing"
			switch rng.Intn(7) {
			case 0: // abandon the committed intent
			case 1, 2:
				definite := rng.Intn(2) == 0
				if err := f.Fail(ctx, definite); err != nil {
					t.Fatal(err)
				}
				state = "uncertain"
				if definite {
					state = "active"
				}
			default:
				next := current
				switch rng.Intn(3) {
				case 0:
					next = keys[rng.Intn(len(keys))]
				case 1:
					next = OAuthRefreshFingerprint(provider, fmt.Sprint(step))
				}
				tx, err := f.BeginPublication(ctx)
				if err != nil {
					t.Fatal(err)
				}
				err = f.FinishTx(ctx, tx, next, "account", 1)
				if a, exists := aliases[next]; exists && a.Retired {
					_ = tx.Rollback()
					if !errors.Is(err, ErrRefreshFamilyChanged) {
						t.Fatal("retired alias accepted for publication")
					}
					break
				}
				if err != nil {
					_ = tx.Rollback()
					t.Fatal(err)
				}
				if rng.Intn(5) == 0 {
					if err := tx.Rollback(); err != nil {
						t.Fatal(err)
					}
					break
				}
				if err := tx.Commit(); err != nil {
					t.Fatal(err)
				}
				match, err := f.PublicationMatches(ctx, next, "account", 1, false)
				if err != nil || !match {
					t.Fatalf("commit not recognized: %v", err)
				}
				generation++
				state = "active"
				if next != current {
					a := aliases[current]
					a.Retired = true
					aliases[current] = a
					keys = append(keys, next)
				}
				aliases[next] = alias{Fingerprint: next, Generation: generation}
				current = next
			}
		}
		if err := f.Release(); err != nil {
			t.Fatal(err)
		}
		var gotState, gotCurrent string
		var gotGen int64
		if err := db.QueryRow(`SELECT generation,state,current_fingerprint FROM credential_refresh_families WHERE id=?`, root).Scan(&gotGen, &gotState, &gotCurrent); err != nil {
			t.Fatal(err)
		}
		if gotGen != generation || gotState != state || gotCurrent != current {
			t.Fatalf("step %d readback generation/state/current=%d/%s/%s", step, gotGen, gotState, gotCurrent)
		}
		var rows []alias
		if err := db.Select(&rows, `SELECT fingerprint,generation,retired FROM credential_refresh_aliases WHERE family_id=?`, root); err != nil {
			t.Fatal(err)
		}
		if len(rows) != len(aliases) {
			t.Fatalf("step %d aliases=%d want=%d", step, len(rows), len(aliases))
		}
		for _, a := range rows {
			if a != aliases[a.Fingerprint] {
				t.Fatalf("step %d unexpected alias %+v", step, a)
			}
		}
	}
}
