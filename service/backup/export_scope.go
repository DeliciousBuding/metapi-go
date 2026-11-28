package backup

import (
	"errors"
	"fmt"
	"strings"

	"github.com/deliciousbuding/metapi-go/store"
)

// AllTables is the full backup/export order, with parent tables before
// children so imports can replay it safely. It is derived from the store
// schema registry minus store.BackupExcludedTables() — the same single source
// of truth that drives AutoMigrate, cmd/migrate and the factory reset — so a
// table added to the schema ships in every type=all backup until somebody
// excludes it by name with a recorded reason. This used to be a hand-copied
// list that had drifted to 28 of 37 tables: product_announcements,
// announcement_dismissals, model_name_redirects, balance_history and
// model_verify_history were silently dropped from every export.
var AllTables = store.BackupTableNames()

// accountsExportScope names the tables an export of type=accounts carries. It
// is a scope declaration, not an ordering: AccountsTables below intersects it
// with the registry-derived backup order, so there is one FK-safe order owner.
var accountsExportScope = map[string]bool{
	"credential_refresh_families": true,
	"credential_refresh_aliases":  true,
	"sites":                       true,
	"site_api_endpoints":          true,
	"site_disabled_models":        true,
	"accounts":                    true,
	"account_tokens":              true,
	"checkin_logs":                true,
	"model_availability":          true,
	"token_model_availability":    true,
	"token_routes":                true,
	"route_group_sources":         true,
	"oauth_route_units":           true,
	"oauth_route_unit_members":    true,
	"route_channels":              true,
	"proxy_video_tasks":           true,
	"proxy_file_objects":          true,
	"admin_background_tasks":      true,
	"downstream_api_keys":         true,
	"downstream_quota_usage":      true,
	"site_announcements":          true,
}

// AccountsTables is the subset exported when type=accounts, in the same
// FK-safe order as AllTables.
var AccountsTables = filterTables(AllTables, accountsExportScope)

// filterTables keeps the members of scope in the order given by tables.
func filterTables(tables []string, scope map[string]bool) []string {
	out := make([]string, 0, len(scope))
	for _, t := range tables {
		if scope[t] {
			out = append(out, t)
		}
	}
	return out
}

var ErrInvalidExportType = errors.New("invalid export type; only all/accounts/preferences are supported")

// excludedTablesFor reports every schema-registry table this payload does NOT
// carry, keyed by table name with the reason. Two kinds of gap are surfaced:
// the deliberate backup exclusions (store.BackupExcludedTables) and, for a
// scoped export type, the tables outside that scope.
//
// It lands in metadata.excluded_tables so a backup file states its own gaps
// instead of leaving an operator to discover them after a restore. The field
// is purely additive: exported_at and version keep their shape, and both
// importers (the tables path and the TS v2.1 path) ignore metadata entirely,
// so existing payloads and existing consumers are unaffected.
func excludedTablesFor(exportType string, exported []string) map[string]string {
	inPayload := make(map[string]bool, len(exported))
	for _, t := range exported {
		inPayload[t] = true
	}
	reasons := store.BackupExcludedTables()
	out := map[string]string{}
	for _, t := range store.SchemaTableNames() {
		if inPayload[t] {
			continue
		}
		if reason, ok := reasons[t]; ok {
			out[t] = reason
			continue
		}
		out[t] = fmt.Sprintf("not part of the %q export scope", exportType)
	}
	return out
}

func TablesForExportType(exportType string) (string, []string, error) {
	normalized := strings.TrimSpace(strings.ToLower(exportType))
	if normalized == "" {
		normalized = "all"
	}

	switch normalized {
	case "all":
		return normalized, AllTables, nil
	case "accounts":
		return normalized, AccountsTables, nil
	case "preferences":
		return normalized, []string{"settings"}, nil
	default:
		return "", nil, ErrInvalidExportType
	}
}

func IsKnownTable(name string) bool {
	for _, table := range AllTables {
		if table == name {
			return true
		}
	}
	return false
}
