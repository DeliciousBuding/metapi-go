package admin

import (
	"net/http"
	"testing"

	"github.com/deliciousbuding/metapi-go/store"
)

func TestTakeoverAccountActionsWithTSIdentityColumns(t *testing.T) {
	db, r := setupTokensTest(t)
	_, id := tokenFixture(t, db, r)
	for _, stmt := range []string{
		"ALTER TABLE accounts ADD COLUMN identity_revision INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE account_tokens ADD COLUMN account_identity_revision INTEGER NOT NULL DEFAULT 1",
		"ALTER TABLE account_tokens ADD COLUMN identity_status TEXT NOT NULL DEFAULT 'active'",
	} {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec("UPDATE accounts SET identity_revision=7 WHERE id=?", id); err != nil {
		t.Fatal(err)
	}
	created := doPostJSON(t, r, "/api/account-tokens", map[string]any{"accountId": id, "token": "sk-fixture"})
	var tokID, generation int64
	err := db.QueryRow("SELECT id, account_identity_revision FROM account_tokens WHERE account_id=?", id).Scan(&tokID, &generation)
	if created.Code != http.StatusOK || err != nil || generation != 7 {
		t.Fatalf("create: http=%d err=%v generation=%d", created.Code, err, generation)
	}
	if err := store.AutoMigrate(db); err != nil {
		t.Fatalf("restart after token creation: %v", err)
	}
	resp := doPostJSON(t, r, "/api/accounts/batch", map[string]any{"ids": []int64{id}, "action": "disable"})
	var status string
	if err := db.Get(&status, "SELECT status FROM accounts WHERE id=?", id); err != nil || status != "disabled" || resp.Code != http.StatusOK {
		t.Errorf("disable: status=%s http=%d err=%v", status, resp.Code, err)
	}
	resp = doPostJSON(t, r, "/api/account-tokens/"+itoa(tokID)+"/default", nil)
	if resp.Code != http.StatusOK {
		t.Errorf("set default: %d %s", resp.Code, resp.Body.String())
	}
}
