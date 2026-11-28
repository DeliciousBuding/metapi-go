package store

import (
	"fmt"
	"log/slog"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/deliciousbuding/metapi-go/config"
)

var (
	// mu serializes database lifecycle changes; activeDB also supports test lookups.
	activeDB atomic.Pointer[DB]
	mu       sync.Mutex
)

// GetDB exposes the active database for test compatibility.
// Returns nil if the database has not been initialized.
func GetDB() *DB {
	return activeDB.Load()
}

// EnsureRuntimeDatabase retains the error-only bootstrap API for existing tests.
func EnsureRuntimeDatabase(cfg *config.Config, rt *config.RuntimeSettings) error {
	_, err := OpenRuntimeDatabase(cfg, rt)
	return err
}

// OpenRuntimeDatabase returns the active database, opening and migrating it on first use.
func OpenRuntimeDatabase(cfg *config.Config, rt *config.RuntimeSettings) (*DB, error) {
	mu.Lock()
	defer mu.Unlock()

	if db := activeDB.Load(); db != nil {
		return db, nil
	}

	// Ensure data directory exists.
	dataDir := cfg.DataDir
	if dataDir == "" {
		dataDir = config.DefaultDataDir
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("bootstrap: failed to create data directory %q: %w", dataDir, err)
	}

	// Determine DSN based on dialect.
	dialect := rt.DbType
	dsn := rt.DbUrl

	if dialect == DialectSQLite {
		sqlitePath := ResolveSQLitePath(dsn, dataDir)
		// Verify the data directory and any existing database file are
		// writable before SQLite opens them, so a Docker bind mount owned by
		// root fails with an actionable message instead of a cryptic SQLite
		// error (issue #849: "readonly database" / "unable to open database file").
		if sqlitePath != ":memory:" {
			if err := probeSQLiteWritable(sqlitePath); err != nil {
				return nil, fmt.Errorf("bootstrap: %w", err)
			}
			if err := ensureSQLiteFilePermissions(sqlitePath); err != nil {
				return nil, fmt.Errorf("bootstrap: %w", err)
			}
		}
		slog.Info("bootstrap: opening SQLite database", "path", sqlitePath)
		dsn = sqlitePath
	} else if dialect == DialectPostgres {
		slog.Info("bootstrap: opening PostgreSQL database", "dsn", maskDSN(dsn))
	} else {
		return nil, fmt.Errorf("bootstrap: unsupported DB_TYPE %q", dialect)
	}

	// Open database connection.
	pool := postgresPoolConfigFromRuntimeConfig(cfg)
	db, err := OpenWithPostgresSSLModeAndPool(dialect, dsn, cfg.PostgresSSLMode(rt.DbSsl), pool)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: failed to open database: %w", err)
	}

	// Run auto-migration (CREATE TABLE IF NOT EXISTS for all 35 tables).
	if err := AutoMigrate(db); err != nil {
		db.Close()
		return nil, fmt.Errorf("bootstrap: auto-migration failed: %w", err)
	}

	// TS→Go reverse-drift detection (SQLite only, warn-only): a database
	// produced by a NEWER TypeScript build may carry columns or migration
	// journal entries this Go build has never seen; surface that at startup
	// instead of crashing at the first SELECT (hb0730 failure mode).
	if db.Dialect == DialectSQLite {
		warnTSSchemaDrift(db)
	}

	activeDB.Store(db)

	logAttrs := []any{"dialect", dialect}
	if dialect == DialectPostgres {
		profile := strings.TrimSpace(cfg.DbProfile)
		if profile == "" {
			profile = config.DefaultDbProfile
		}
		logAttrs = append(logAttrs,
			"db_profile", profile,
			"max_open_conns", pool.MaxOpenConns,
			"max_idle_conns", pool.MaxIdleConns,
			"conn_max_lifetime_sec", cfg.DbConnMaxLifetimeSec,
			"conn_max_idle_time_sec", cfg.DbConnMaxIdleTimeSec,
			"application_name", pool.ApplicationName,
		)
		if pool.MaxOpenConns <= 2 {
			slog.Warn("bootstrap: small PostgreSQL pool — MaxOpenConns must stay ≤ role CONNECTION LIMIT; scheduler leases degrade to process-local when pool is tiny",
				"max_open_conns", pool.MaxOpenConns,
				"db_profile", profile,
			)
		}
	}
	slog.Info("bootstrap: database ready", logAttrs...)
	return db, nil
}

func postgresPoolConfigFromRuntimeConfig(cfg *config.Config) PostgresPoolConfig {
	// Preserve compatibility for tests and embedders that construct Config
	// directly instead of using config.Load, which populates defaults.
	if cfg.DbMaxOpenConns == 0 &&
		cfg.DbMaxIdleConns == 0 &&
		cfg.DbConnMaxLifetimeSec == 0 &&
		cfg.DbConnMaxIdleTimeSec == 0 {
		pool := DefaultPostgresPoolConfig()
		pool.ApplicationName = resolvePostgresApplicationName(cfg)
		return pool
	}
	return PostgresPoolConfig{
		MaxOpenConns:    cfg.DbMaxOpenConns,
		MaxIdleConns:    cfg.DbMaxIdleConns,
		ConnMaxLifetime: time.Duration(cfg.DbConnMaxLifetimeSec) * time.Second,
		ConnMaxIdleTime: time.Duration(cfg.DbConnMaxIdleTimeSec) * time.Second,
		ApplicationName: resolvePostgresApplicationName(cfg),
	}
}

func resolvePostgresApplicationName(cfg *config.Config) string {
	if cfg != nil {
		if name := strings.TrimSpace(cfg.DbApplicationName); name != "" {
			return name
		}
	}
	host, err := os.Hostname()
	if err != nil || strings.TrimSpace(host) == "" {
		host = "unknown"
	}
	// Keep pg application_name short and operator-friendly.
	host = strings.ReplaceAll(host, " ", "-")
	if len(host) > 48 {
		host = host[:48]
	}
	return "metapi-" + host
}

// CloseDatabase closes the active database connection and resets the
// initialized flag so EnsureRuntimeDatabase can be called again.
func CloseDatabase() error {
	mu.Lock()
	defer mu.Unlock()
	if db := activeDB.Swap(nil); db != nil {
		return db.Close()
	}
	return nil
}

// OverrideDB replaces the active database singleton with the given DB.
// Retained for test fixtures that inject a pre-configured connection.
func OverrideDB(db *DB) {
	mu.Lock()
	defer mu.Unlock()
	activeDB.Store(db)
}

// maskDSN redacts the password portion of a PostgreSQL connection string for logging.
func maskDSN(dsn string) string {
	result := dsn
	atIdx := -1
	for i := len(dsn) - 1; i >= 0; i-- {
		if dsn[i] == '@' {
			atIdx = i
			break
		}
	}
	if atIdx > 0 {
		for i := atIdx - 1; i >= 0; i-- {
			if dsn[i] == ':' {
				result = dsn[:i+1] + "***" + dsn[atIdx:]
				break
			}
		}
	}
	return result
}
