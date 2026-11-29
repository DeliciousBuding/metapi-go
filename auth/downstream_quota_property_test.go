package auth

import (
	"fmt"
	"math"
	"math/rand"
	"testing"
	"testing/synctest"
	"time"

	"github.com/deliciousbuding/metapi-go/internal/sqlitetest"
	"github.com/deliciousbuding/metapi-go/store"
)

func TestPropertyQuotaLedger(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) { checkQuotaLedger(t, sqlitetest.Open(t)) })
	t.Run("postgres", func(t *testing.T) { checkQuotaLedger(t, openQuotaPostgres(t)) })
}

func TestPropertyQuotaCalendarBoundary(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		db := sqlitetest.Open(t)
		limit := int64(1)
		q := store.DownstreamQuota{Requests: &limit, Period: store.DownstreamQuotaPeriod{
			Type: "calendar_duration", CalendarDuration: &store.DownstreamQuotaDuration{Unit: "day", Value: 1},
		}}
		id := insertQuotaKey(t, db, "fixture-calendar", q)
		_, end, err := q.Window(time.Now())
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Until(time.UnixMilli(end)) - time.Millisecond)
		prior, result := reserveManagedKeyQuota(db, id, &q, 1)
		if !result.OK || ExplainManagedKeyQuota(db, id, &q).Blocker != "over_quota" {
			t.Fatal("last millisecond of prior day did not hold the slot")
		}
		time.Sleep(time.Millisecond)
		explained := ExplainManagedKeyQuota(db, id, &q)
		fresh, result := reserveManagedKeyQuota(db, id, &q, 1)
		if explained.Blocker != "" || explained.RequestsUsed != 0 || !result.OK || fresh == prior {
			t.Fatal("new day did not open a fresh slot")
		}
		ReleaseManagedKeyQuotaReservation(db, prior)
		if ExplainManagedKeyQuota(db, id, &q).RequestsUsed != 1 {
			t.Fatal("release crossed into a different reservation")
		}
	})
}

func checkQuotaLedger(t *testing.T, db *store.DB) {
	t.Helper()
	rng := rand.New(rand.NewSource(7))
	reqMax, tokenMax, costMax := int64(4), int64(9), 4.0
	q := store.DownstreamQuota{
		Requests: &reqMax, TotalTokens: &tokenMax, Cost: &costMax,
		Period: store.DownstreamQuotaPeriod{Type: "past_duration", PastDuration: &store.DownstreamQuotaDuration{Value: 1, Unit: "hour"}},
	}
	id := insertQuotaKey(t, db, "fixture-quota", q)
	type hold struct {
		id     string
		tokens int64
		age    time.Duration
		active bool
	}
	type event struct {
		key    string
		tokens *int64
		cost   *float64
		age    time.Duration
	}
	var holds []hold
	var events []event
	// Move the fixture's timestamps backwards together to advance its logical clock.
	// Seventeen minutes crosses both 30- and 60-minute edges without wall-clock ties.
	const tick = 17 * time.Minute
	for step := 0; step <= *propertySteps; step++ {
		var requests, tokens, unknownTokens, unknownCost int64
		var cost float64
		for _, h := range holds {
			if h.active && h.age <= 30*time.Minute {
				requests++
				tokens += h.tokens
			}
		}
		for _, e := range events {
			if e.age >= time.Hour {
				continue
			}
			requests++
			if e.tokens == nil {
				unknownTokens++
			} else {
				tokens += *e.tokens
			}
			if e.cost == nil {
				unknownCost++
			} else {
				cost += *e.cost
			}
		}
		blocker := ""
		if unknownTokens+unknownCost > 0 {
			blocker = "quota_usage_unknown"
		} else if requests >= reqMax || tokens >= tokenMax || cost >= costMax {
			blocker = "over_quota"
		}
		got := ExplainManagedKeyQuota(db, id, &q)
		if got.RequestsUsed != requests || got.TokensUsed != tokens || got.UnknownTokens != unknownTokens || got.UnknownCost != unknownCost || got.CostUsed != cost || got.Blocker != blocker {
			t.Fatalf("step %d explanation=%+v want requests=%d tokens=%d cost=%v unknown=%d/%d blocker=%q", step, got, requests, tokens, cost, unknownTokens, unknownCost, blocker)
		}
		// Each expected physical hold keeps its identity until release, settlement or successful cleanup.
		var persisted []string
		if err := db.Select(&persisted, `SELECT reservation_id FROM downstream_quota_reservations WHERE key_id=?`, id); err != nil {
			t.Fatal(err)
		}
		active := map[string]bool{}
		for _, h := range holds {
			if h.active {
				active[h.id] = true
			}
		}
		if len(active) != len(persisted) {
			t.Fatalf("step %d: hold count %d want %d", step, len(persisted), len(active))
		}
		for _, key := range persisted {
			if !active[key] {
				t.Fatalf("step %d unexpected hold %q", step, key)
			}
		}
		if step == *propertySteps {
			break
		}
		op := rng.Intn(8)
		if step < 10 {
			op = []int{0, 0, 3, 4, 6, 6, 0, 3, 5, 7}[step]
		}
		index := 0
		if len(holds) > 0 {
			index = rng.Intn(len(holds))
		}
		switch op {
		case 0, 1, 2:
			estimate := int64(rng.Intn(8) - 1)
			if step < 2 {
				estimate = 1
			}
			if step%13 == 12 {
				estimate = math.MaxInt64
			}
			reserve := max(estimate, 1)
			want := blocker
			if want == "" && reserve > tokenMax-tokens {
				want = "over_quota"
			}
			key, res := reserveManagedKeyQuota(db, id, &q, estimate)
			if res.OK != (want == "") || res.Reason != want || (key != "") != res.OK {
				t.Fatalf("step %d estimate=%d result=%+v want blocker=%q", step, estimate, res, want)
			}
			if res.OK {
				for i := range holds {
					if holds[i].age > quotaReservationTTL {
						holds[i].active = false
					}
				}
				holds = append(holds, hold{id: key, tokens: reserve, active: true})
			}
		case 3, 7:
			if len(holds) == 0 {
				continue
			}
			h := &holds[index]
			n, c := int64(rng.Intn(7)), 0.5
			e := event{key: fmt.Sprintf("fixture-%d", step), tokens: &n, cost: &c}
			if op == 7 {
				if step%2 == 0 {
					e.cost = nil
				} else {
					e.tokens = nil
				}
			}
			if err := settleManagedKeyQuotaUsage(db, id, h.id, e.key, time.Now().UnixMilli(), e.tokens, e.cost); err != nil {
				t.Fatal(err)
			}
			h.active = false
			events = append(events, e)
		case 4:
			if len(events) == 0 {
				continue
			}
			e := events[rng.Intn(len(events))]
			if err := settleManagedKeyQuotaUsage(db, id, holds[index].id, e.key, time.Now().UnixMilli(), e.tokens, e.cost); err != nil {
				t.Fatal(err)
			}
		case 5:
			if len(holds) > 0 {
				ReleaseManagedKeyQuotaReservation(db, holds[index].id)
				holds[index].active = false
			}
		case 6:
			if _, err := db.Exec(`UPDATE downstream_quota_usage SET occurred_at=occurred_at-? WHERE key_id=?`, tick.Milliseconds(), id); err != nil {
				t.Fatal(err)
			}
			if _, err := db.Exec(`UPDATE downstream_quota_reservations SET created_at=created_at-?,window_start=window_start-?,window_end=window_end-? WHERE key_id=?`, tick.Milliseconds(), tick.Milliseconds(), tick.Milliseconds(), id); err != nil {
				t.Fatal(err)
			}
			for i := range holds {
				holds[i].age += tick
			}
			for i := range events {
				events[i].age += tick
			}
		}
	}
}
