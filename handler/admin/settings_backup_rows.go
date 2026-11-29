package admin

import (
	"fmt"
	"strings"

	backupsvc "github.com/deliciousbuding/metapi-go/service/backup"
)

// importTableRowsWithConn inserts rows into a table using a shared connection,
// skipping conflicts on primary key. Backup imports pass a shared transaction.
// It returns the number of rows inserted and the number of rows skipped by
// policy (runtime-local settings keys).
func importTableRowsWithConn(conn backupImportConn, table string, rows []map[string]any) (int64, int64, error) {
	if !backupsvc.IsKnownTable(table) {
		return 0, 0, fmt.Errorf("unknown table: %s", table)
	}
	if len(rows) == 0 {
		return 0, 0, nil
	}
	knownColumns, boolColumns, err := tableColumns(conn, table)
	if err != nil {
		return 0, 0, err
	}

	var imported int64
	var skipped int64
	for _, row := range rows {
		if len(row) == 0 {
			continue
		}
		skip, err := prepareBackupRow(table, row, knownColumns, boolColumns)
		if err != nil {
			return 0, 0, err
		}
		if skip {
			skipped++
			continue
		}
		columns := make([]string, 0, len(row))
		values := make([]any, 0, len(row))

		for col, val := range row {
			columns = append(columns, col)
			values = append(values, val)
		}

		// Build dialect-aware INSERT with correct placeholders.
		var query string
		driverName := conn.DriverName()
		switch driverName {
		case "pgx", "postgres":
			placeholders := make([]string, 0, len(columns))
			for i := range columns {
				placeholders = append(placeholders, fmt.Sprintf("$%d", i+1))
			}
			query = fmt.Sprintf("INSERT INTO %s (%s) VALUES (%s) ON CONFLICT DO NOTHING",
				quoteIdentifier(table),
				strings.Join(quoteIdentifiers(columns), ", "),
				strings.Join(placeholders, ", "),
			)
		default: // sqlite, sqlite3
			placeholders := make([]string, 0, len(columns))
			for i := 0; i < len(columns); i++ {
				placeholders = append(placeholders, "?")
			}
			query = fmt.Sprintf("INSERT OR IGNORE INTO %s (%s) VALUES (%s)",
				quoteIdentifier(table),
				strings.Join(quoteIdentifiers(columns), ", "),
				strings.Join(placeholders, ", "),
			)
		}

		result, err := conn.Exec(query, values...)
		if err != nil {
			return 0, 0, fmt.Errorf("insert row: %w", err)
		}
		n, _ := result.RowsAffected()
		imported += n
	}

	return imported, skipped, nil
}

// prepareBackupRow applies the same column and domain rules to preview and restore.
// It normalizes valid legacy timestamps and SQLite boolean cells in the decoded row.
func prepareBackupRow(table string, row map[string]any, knownColumns, boolColumns map[string]bool) (skip bool, err error) {
	if backupImportMaxColumnsPerRow > 0 && len(row) > backupImportMaxColumnsPerRow {
		return false, backupImportClientError{
			message: fmt.Sprintf("row has %d columns, exceeds limit %d", len(row), backupImportMaxColumnsPerRow),
		}
	}
	if shouldSkipBackupImportRow(table, row) {
		return true, nil
	}
	if err := validateBackupImportRow(table, row); err != nil {
		return false, err
	}

	for col, val := range row {
		if !knownColumns[col] {
			return false, backupImportClientError{message: fmt.Sprintf("unknown column for table %s; check the backup schema", table)}
		}
		if err := validateBackupImportCellValue(col, val); err != nil {
			return false, err
		}
		if boolColumns[col] {
			coerced, err := coerceBackupBoolCellValue(col, val)
			if err != nil {
				return false, err
			}
			row[col] = coerced
		}
	}
	return false, nil
}

func tableColumns(conn backupImportConn, table string) (map[string]bool, map[string]bool, error) {
	if !backupsvc.IsKnownTable(table) {
		return nil, nil, fmt.Errorf("unknown table: %s", table)
	}

	query := fmt.Sprintf("SELECT * FROM %s LIMIT 0", quoteIdentifier(table))
	rows, err := conn.Query(query)
	if err != nil {
		return nil, nil, fmt.Errorf("read table columns: %w", err)
	}
	defer rows.Close()

	cols, err := rows.Columns()
	if err != nil {
		return nil, nil, fmt.Errorf("read table columns: %w", err)
	}

	allowed := make(map[string]bool, len(cols))
	for _, col := range cols {
		allowed[col] = true
	}

	boolCols := make(map[string]bool)
	if colTypes, err := rows.ColumnTypes(); err == nil {
		for _, ct := range colTypes {
			dbType := strings.ToUpper(strings.TrimSpace(ct.DatabaseTypeName()))
			if dbType == "BOOL" || dbType == "BOOLEAN" {
				boolCols[ct.Name()] = true
			}
		}
	}
	return allowed, boolCols, nil
}

func quoteIdentifiers(columns []string) []string {
	quoted := make([]string, 0, len(columns))
	for _, col := range columns {
		quoted = append(quoted, quoteIdentifier(col))
	}
	return quoted
}

func quoteIdentifier(identifier string) string {
	return `"` + strings.ReplaceAll(identifier, `"`, `""`) + `"`
}
