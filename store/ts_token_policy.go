package store

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// IsMaskedTokenValue recognizes both TS key masking formats.
func IsMaskedTokenValue(token string) bool {
	return strings.ContainsAny(token, "*•")
}

// TS policy fields have no Go equivalent. Check even disabled tokens: a
// later sync, default repair or accounts.api_token fallback can reuse them.
// In TS only SQL NULL means unrestricted. An empty list or malformed text
// denies every model. The token's own revision is not the account generation.
func checkTSTokenPolicy(token map[string]any, accountRevision any, hasAccountRevision bool) error {
	id, _ := token["id"].(int64)
	if token["model_allowlist"] != nil {
		return fmt.Errorf("token id %d: unsupported model_allowlist (expected SQL NULL)", id)
	}
	if status, present := token["identity_status"]; present && status != "active" {
		return fmt.Errorf("token id %d: unsupported identity_status (expected active)", id)
	}
	if revision, present := token["account_identity_revision"]; present || hasAccountRevision {
		current, _ := accountRevision.(int64)
		if current <= 0 || revision != current {
			return fmt.Errorf("token id %d: account_identity_revision missing or inconsistent with accounts.identity_revision", id)
		}
	}
	// The TS created_disabled marker keeps a masked key disabled after
	// hydration. Go doesn't implement that transition. Also guard the copy
	// builder's legacy enabled=true fallback against NULL or corrupt flags.
	status, hasStatus := token["value_status"]
	if hasStatus && status != "ready" && status != "masked_pending" {
		return fmt.Errorf("token id %d: invalid value_status", id)
	}
	key, _ := token["token"].(string)
	masked := status == "masked_pending" || IsMaskedTokenValue(key)
	if token["source"] == "created_disabled" && masked {
		return fmt.Errorf("token id %d: unsupported created_disabled pending token", id)
	}
	if enabled, present := token["enabled"]; present {
		switch enabled {
		case true, int64(1):
			if masked {
				return fmt.Errorf("token id %d: enabled masked token", id)
			}
		case false, int64(0):
		default:
			return fmt.Errorf("token id %d: invalid enabled flag", id)
		}
	} else if _, hasIdentity := token["identity_status"]; hasIdentity || hasAccountRevision || masked {
		return fmt.Errorf("token id %d: missing enabled flag", id)
	}
	return nil
}

// Check the actual snapshot used for inserts, before opening the destination.
func checkTSSnapshot(snapshot map[string][]map[string]any) error {
	for _, site := range snapshot["sites"] {
		if preset, present := site["checkin_preset"]; present && preset != "auto" {
			return errTSCheckinPreset
		}
	}
	revisions := make(map[int64]any)
	for _, account := range snapshot["accounts"] {
		if revision, present := account["identity_revision"]; present {
			id, _ := account["id"].(int64)
			revisions[id] = revision
		}
	}
	owners := make(map[int64]int64, len(snapshot["account_tokens"]))
	for _, token := range snapshot["account_tokens"] {
		accountID, _ := token["account_id"].(int64)
		revision, present := revisions[accountID]
		if err := checkTSTokenPolicy(token, revision, present); err != nil {
			return err
		}
		id, _ := token["id"].(int64)
		owners[id] = accountID
	}
	for _, channel := range snapshot["route_channels"] {
		if channel["token_id"] == nil {
			continue // account fallback, OAuth unit, or legacy schema
		}
		id, ok := channel["token_id"].(int64)
		owner, exists := owners[id]
		if !ok || !exists || owner != channel["account_id"] {
			return errTSChannelOwner
		}
	}
	return nil
}

var (
	errTSCheckinPreset = errors.New("unsupported sites.checkin_preset (expected auto)")
	errTSChannelOwner  = errors.New("route_channels.token_id must reference an account_tokens row owned by the channel account")
)

// Check before DDL on every boot. Older databases may not have token_id
// or account_tokens. A NULL token_id needs no binding, even for OAuth units.
func checkTSTakeover(db *DB) error {
	hasPreset, err := columnExists(db, "sites", "checkin_preset")
	if err != nil {
		return err
	}
	if hasPreset {
		var unsupported bool
		if err := db.Get(&unsupported, "SELECT EXISTS (SELECT 1 FROM sites WHERE checkin_preset IS NULL OR checkin_preset <> 'auto')"); err != nil {
			return err
		}
		if unsupported {
			return errTSCheckinPreset
		}
	}
	hasTokens, err := tableExists(db, "account_tokens")
	if err != nil {
		return err
	}
	hasTokenID, err := columnExists(db, "route_channels", "token_id")
	if err != nil {
		return err
	}
	if hasTokenID {
		query := "SELECT EXISTS (SELECT 1 FROM route_channels c WHERE c.token_id IS NOT NULL"
		if hasTokens {
			query += " AND NOT EXISTS (SELECT 1 FROM account_tokens t WHERE t.id = c.token_id AND t.account_id = c.account_id)"
		}
		var inconsistent bool
		if err := db.Get(&inconsistent, query+")"); err != nil {
			return err
		}
		if inconsistent {
			return errTSChannelOwner
		}
	}
	if !hasTokens {
		return nil
	}
	return checkTSTakeoverTokens(db)
}

func checkTSTakeoverTokens(db *DB) error {
	columns, err := targetColumns(db, "account_tokens")
	if err != nil {
		return err
	}
	fields := []string{"t.id"}
	for _, column := range []string{"model_allowlist", "identity_status", "account_identity_revision", "source", "value_status", "enabled", "token"} {
		if slices.Contains(columns, column) {
			fields = append(fields, "t."+column)
		}
	}
	hasRevision, err := columnExists(db, "accounts", "identity_revision")
	if err != nil {
		return err
	}
	from := " FROM account_tokens t"
	if hasRevision {
		fields = append(fields, "a.identity_revision")
		from += " LEFT JOIN accounts a ON a.id = t.account_id"
	}
	rows, err := db.Queryx("SELECT " + strings.Join(fields, ", ") + from)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		token := make(map[string]any)
		if err := rows.MapScan(token); err != nil {
			return err
		}
		if err := checkTSTokenPolicy(token, token["identity_revision"], hasRevision); err != nil {
			return err
		}
	}
	return rows.Err()
}
