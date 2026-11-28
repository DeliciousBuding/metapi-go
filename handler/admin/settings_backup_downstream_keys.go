package admin

import (
	"fmt"
	"strings"
)

// downstreamKeyValues extracts the unique, payload-ordered key values from
// downstream_api_keys rows.
func downstreamKeyValues(rows []map[string]any) []string {
	seen := map[string]bool{}
	var out []string
	for _, row := range rows {
		key, ok := row["key"].(string)
		if !ok || key == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, key)
	}
	return out
}

// queryExistingDownstreamKeysOnConn returns which of keys already exist in
// downstream_api_keys, chunked to stay under SQL variable limits.
func queryExistingDownstreamKeysOnConn(conn backupImportConn, keys []string) map[string]bool {
	out := map[string]bool{}
	if len(keys) == 0 {
		return out
	}
	pgStyle := false
	switch conn.DriverName() {
	case "pgx", "postgres":
		pgStyle = true
	}
	const chunkSize = 500
	for start := 0; start < len(keys); start += chunkSize {
		end := start + chunkSize
		if end > len(keys) {
			end = len(keys)
		}
		chunk := keys[start:end]
		placeholders := make([]string, len(chunk))
		args := make([]any, len(chunk))
		for i, value := range chunk {
			if pgStyle {
				placeholders[i] = fmt.Sprintf("$%d", i+1)
			} else {
				placeholders[i] = "?"
			}
			args[i] = value
		}
		query := fmt.Sprintf(`SELECT "key" FROM "downstream_api_keys" WHERE "key" IN (%s)`,
			strings.Join(placeholders, ","))
		rows, err := conn.Query(query, args...)
		if err != nil {
			// Best-effort reporting: a read failure degrades to "no existing
			// keys known" rather than blocking the import itself.
			return out
		}
		for rows.Next() {
			var value string
			if err := rows.Scan(&value); err == nil {
				out[value] = true
			}
		}
		_ = rows.Close()
	}
	return out
}

// downstreamNamesForNewKeys returns the names of the downstream_api_keys
// entries present after the import but not before, in payload order. Only
// names are returned: key values must never surface in import responses or
// audit events. The name comes from the first payload row carrying each key,
// which is the row ON CONFLICT DO NOTHING admits.
func downstreamNamesForNewKeys(rows []map[string]any, candidates []string, before, after map[string]bool) []string {
	if len(candidates) == 0 {
		return nil
	}
	namesByKey := make(map[string]string, len(candidates))
	for _, row := range rows {
		key, ok := row["key"].(string)
		if !ok || key == "" {
			continue
		}
		if _, exists := namesByKey[key]; exists {
			continue
		}
		name, _ := row["name"].(string)
		namesByKey[key] = name
	}
	var out []string
	for _, key := range candidates {
		if after[key] && !before[key] {
			out = append(out, namesByKey[key])
		}
	}
	return out
}
