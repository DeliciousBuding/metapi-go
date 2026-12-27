package backup

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/deliciousbuding/metapi-go/service"
)

// TS backupValidation.ts and accountTokenModelPolicy.ts (b061c6db).
// The Go tables cannot enforce quarantine, identity generations or a token
// model allowlist. Only consume those fields after verifying that the token
// is unrestricted and belongs to the exported account. Parents are read first.
type tsV21Bindings struct {
	accountRevisions map[int64]int64
	tokenOwners      map[int64]int64
	routeIDs         map[int64]bool
}

func (p tsV21Bindings) checkRow(section string, row, converted map[string]any) error {
	switch section {
	case "sites":
		if preset, ok := row["checkinPreset"]; ok && preset != "auto" {
			return errors.New("unsupported checkinPreset; only auto is supported")
		}
		delete(row, "checkinPreset")
	case "accounts":
		id, ok := converted["id"].(int64)
		if _, declared := row["identityRevision"]; declared && !ok {
			return errors.New("identityRevision requires an account id")
		}
		revision, err := tsV21Revision(row, "identityRevision")
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		if _, exists := p.accountRevisions[id]; exists {
			return errors.New("duplicate account id")
		}
		p.accountRevisions[id] = revision
	case "accountTokens":
		return p.checkToken(row, converted)
	case "tokenRoutes":
		if id, ok := converted["id"].(int64); ok {
			if p.routeIDs[id] {
				return errors.New("duplicate route id")
			}
			p.routeIDs[id] = true
		}
	case "routeChannels":
		route, _ := converted["route_id"].(int64)
		if !p.routeIDs[route] {
			return errors.New("routeId does not reference an exported route")
		}
		account, _ := converted["account_id"].(int64)
		if _, found := p.accountRevisions[account]; !found {
			return errors.New("accountId does not reference an exported account")
		}
		if id, ok := converted["token_id"].(int64); ok {
			owner, found := p.tokenOwners[id]
			if !found || owner != account {
				return errors.New("tokenId does not belong to accountId")
			}
		}
	}
	return nil
}

func (p tsV21Bindings) checkToken(row, converted map[string]any) error {
	status, hasStatus := row["identityStatus"]
	if hasStatus && status != "active" {
		return errors.New("unsupported identityStatus; only active tokens can be imported")
	}
	// Only a missing field or JSON null means unrestricted. Even "[]" and
	// malformed persisted policies deny all models in the TS router.
	if row["modelAllowlist"] != nil {
		return errors.New("cannot enforce modelAllowlist")
	}
	delete(row, "identityStatus")
	delete(row, "modelAllowlist")

	// Explicit token channels in Go check enabled before dispatch. A masked
	// placeholder may only be restored if it stays disabled.
	if value, ok := converted["value_status"]; ok && value != service.TokenValueStatusReady && value != service.TokenValueStatusMaskedPending {
		return errors.New("unsupported valueStatus")
	}
	token, _ := converted["token"].(string)
	if converted["value_status"] == service.TokenValueStatusMaskedPending || service.IsMaskedTokenValue(token) {
		// Go sync matches exact keys. It cannot carry a created_disabled
		// decision from a placeholder to a later full upstream credential.
		if converted["source"] == "created_disabled" {
			return errors.New("cannot preserve created_disabled for a masked or pending token")
		}
		if converted["enabled"] != false {
			return errors.New("masked token or pending valueStatus requires enabled=false")
		}
	}
	// TS externalAccountTokenSource reserves automatic recovery for locally
	// observed upstream outages. Backups cannot grant that eligibility.
	if converted["source"] == "sync_unavailable" {
		converted["source"] = "sync"
	}

	// revision is the token's edit version, independent of its owner.
	if _, err := tsV21Revision(row, "revision"); err != nil {
		return err
	}
	revision, err := tsV21Revision(row, "accountIdentityRevision")
	if err != nil {
		return err
	}
	owner, _ := converted["account_id"].(int64)
	current, found := p.accountRevisions[owner]
	if !found {
		return errors.New("accountId does not reference an exported account")
	}
	if revision != current {
		return errors.New("accountIdentityRevision does not match account identityRevision")
	}
	if id, ok := converted["id"].(int64); ok {
		if _, exists := p.tokenOwners[id]; exists {
			return errors.New("duplicate token id")
		}
		p.tokenOwners[id] = owner
	}
	return nil
}

// A local ID collision proves nothing about the exported identity. Remove
// each inserted parent from the source indexes. A full duplicate
// import adds no relationships and remains a no-op. Preview uses planned
// inserts, while import uses the transaction's actual ON CONFLICT results.
func (b tsV21Bindings) inserted(table string, row map[string]any) error {
	id, _ := row["id"].(int64)
	accountID, _ := row["account_id"].(int64)
	switch table {
	case "accounts":
		delete(b.accountRevisions, id)
	case "account_tokens":
		if _, pending := b.accountRevisions[accountID]; pending {
			return TSV21ClientError{Message: "import failed: cannot verify accountIdentityRevision for an existing account"}
		}
		delete(b.tokenOwners, id)
	case "token_routes":
		delete(b.routeIDs, id)
	case "route_channels":
		tokenID, _ := row["token_id"].(int64)
		routeID, _ := row["route_id"].(int64)
		if b.accountRevisions[accountID] != 0 || b.tokenOwners[tokenID] != 0 || b.routeIDs[routeID] {
			return TSV21ClientError{Message: "import failed: cannot verify route channel identity for an existing account, token or route"}
		}
	}
	return nil
}

func tsV21Revision(row map[string]any, field string) (int64, error) {
	value, present := row[field]
	if !present {
		return 1, nil
	}
	delete(row, field)
	return tsV21PositiveInteger(value, field)
}

func tsV21PositiveInteger(value any, field string) (int64, error) {
	number, _ := value.(json.Number)
	n, err := number.Int64()
	if err != nil || n < 1 || n > 1<<53-1 {
		return 0, fmt.Errorf("%s must be a positive safe integer", field)
	}
	return n, nil
}
