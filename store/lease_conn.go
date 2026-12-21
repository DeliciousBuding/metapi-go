package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"sync"
)

// leaseConn is the dedicated PostgreSQL connection that carries this
// process's session-level advisory locks. It is deliberately separate from the
// application pool: a lease is held for the length of a scheduler pass
// (minutes), and a connection parked for that long must not be able to take
// an application connection away from request handlers or the readiness probe
// (issue #1701).
//
// One connection carries every lock, so the cost is one connection however
// many leases are held. Callers tell locks apart by key; database/sql
// serialises the short lock statements on the connection.
//
// A connection that failed a statement is never reused: its session state is
// unknown and the server may have ended it, releasing every lock it carried.
// The next caller gets a fresh connection.
type leaseConn struct {
	mu   sync.Mutex
	dsn  string
	pool *sql.DB
	conn *sql.Conn
}

// TryAdvisoryLock takes the session-level advisory lock key when no other
// session holds it. It reports false without an error when the lock is taken.
//
// The lock lives on the database's dedicated lease connection, not on the
// application pool. PostgreSQL grants the same key again within one session,
// so a caller that must not re-enter its own lock has to track what it holds.
func (db *DB) TryAdvisoryLock(ctx context.Context, key int64) (bool, error) {
	return db.lease.advisory(ctx, "SELECT pg_try_advisory_lock($1)", key)
}

// AdvisoryUnlock releases the session-level advisory lock key. It reports
// false when this process's lease connection does not hold the lock.
func (db *DB) AdvisoryUnlock(ctx context.Context, key int64) (bool, error) {
	return db.lease.advisory(ctx, "SELECT pg_advisory_unlock($1)", key)
}

// Close closes the application pool and the dedicated lease connection.
func (db *DB) Close() error {
	if db == nil {
		return nil
	}
	var err error
	if db.lease != nil {
		err = db.lease.close()
	}
	if db.DB != nil {
		err = errors.Join(err, db.DB.Close())
	}
	return err
}

func (l *leaseConn) advisory(ctx context.Context, query string, key int64) (bool, error) {
	if l == nil {
		return false, errors.New("store: advisory locks need a PostgreSQL database opened through store.Open")
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	conn, err := l.pinned(ctx)
	if err != nil {
		return false, err
	}
	var result bool
	if err := conn.QueryRowContext(ctx, query, key).Scan(&result); err != nil {
		l.discard()
		return false, err
	}
	return result, nil
}

// pinned returns the connection every advisory lock is taken on, opening the
// dedicated pool and its single connection on first use.
func (l *leaseConn) pinned(ctx context.Context) (*sql.Conn, error) {
	if l.conn != nil {
		return l.conn, nil
	}
	if l.pool == nil {
		pool, err := sql.Open("pgx", l.dsn)
		if err != nil {
			return nil, fmt.Errorf("store: open advisory-lock pool: %w", err)
		}
		pool.SetMaxOpenConns(1)
		pool.SetMaxIdleConns(1)
		l.pool = pool
	}
	conn, err := l.pool.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: open advisory-lock connection: %w", err)
	}
	l.conn = conn
	return conn, nil
}

// discard ends the current connection. driver.ErrBadConn makes database/sql
// close the backend instead of returning the session to the pool.
func (l *leaseConn) discard() {
	if l.conn == nil {
		return
	}
	_ = l.conn.Raw(func(any) error { return driver.ErrBadConn })
	l.conn = nil
}

func (l *leaseConn) close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	var err error
	if l.conn != nil {
		err = l.conn.Close()
		l.conn = nil
	}
	if l.pool != nil {
		err = errors.Join(err, l.pool.Close())
		l.pool = nil
	}
	return err
}
