package store

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/jackc/pgx/v5/pgconn"
)

// ErrLeaseConnLost reports that the lease connection has no usable session:
// a statement failed in a way that leaves the session in an unknown state
// (or no session could be opened), and the store ended it. Ending a session
// releases every advisory lock it carried, so a caller that still needs a
// lock must re-take it on the replacement connection and must not treat the
// locks it held as still held.
var ErrLeaseConnLost = errors.New("store: lease connection lost")

var errLeaseConnClosed = errors.New("store: lease connection is closed")

// advisoryLockHeldQuery reports whether the session running it holds the
// advisory lock taken with pg_try_advisory_lock(bigint). PostgreSQL stores a
// bigint key as classid = high 32 bits, objid = low 32 bits, objsubid = 1.
// The cast keeps the parameter a bigint: without it the planner infers int4
// from the arithmetic and keys outside that range fail to encode.
const advisoryLockHeldQuery = `SELECT EXISTS (
	SELECT 1 FROM pg_locks
	WHERE locktype = 'advisory' AND granted AND pid = pg_backend_pid()
	  AND classid = (($1::bigint >> 32) & 4294967295)::oid
	  AND objid = ($1::bigint & 4294967295)::oid
	  AND objsubid = 1)`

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
// The connection tracks the keys its session holds. Hard constraint: a second
// TryAdvisoryLock for a key it already holds returns false without touching
// the server. PostgreSQL grants the same key again within one session and
// stacks the grant, so without this guard a second caller in the process
// would re-enter a lock the first still owns and one unlock would not release
// it. Callers rely on false here for in-process exclusion.
//
// A statement that fails without a server reply leaves the session in an
// unknown state and is never retried on it: the connection is ended, and with
// it every lock it carried. A statement the server rejected without ending
// the session leaves the session, and the held set, untouched.
type leaseConn struct {
	mu     sync.Mutex
	dsn    string
	pool   *sql.DB
	conn   *sql.Conn
	held   map[int64]struct{}
	closed bool
}

// TryAdvisoryLock takes the session-level advisory lock key when no other
// session holds it. It reports false without an error when the lock is taken
// or when this connection already holds key.
//
// The lock lives on the database's dedicated lease connection, not on the
// application pool. An error wrapping ErrLeaseConnLost means the session is
// gone and every lock it carried was released.
func (db *DB) TryAdvisoryLock(ctx context.Context, key int64) (bool, error) {
	l, err := db.advisoryConn()
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false, errLeaseConnClosed
	}
	if _, ok := l.held[key]; ok {
		return false, nil
	}
	locked, err := l.runLocked(ctx, "SELECT pg_try_advisory_lock($1)", key)
	if err != nil || !locked {
		return false, err
	}
	if l.held == nil {
		l.held = make(map[int64]struct{})
	}
	l.held[key] = struct{}{}
	return true, nil
}

// AdvisoryUnlock releases the session-level advisory lock key. It reports
// false when this connection does not hold the lock.
func (db *DB) AdvisoryUnlock(ctx context.Context, key int64) (bool, error) {
	l, err := db.advisoryConn()
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false, errLeaseConnClosed
	}
	if _, ok := l.held[key]; !ok {
		return false, nil
	}
	released, err := l.runLocked(ctx, "SELECT pg_advisory_unlock($1)", key)
	if err != nil {
		return false, err
	}
	// Whatever the server answered, this connection no longer counts the key
	// as held: a false answer means the session had already lost it.
	delete(l.held, key)
	return released, nil
}

// HoldsAdvisoryLock verifies on the server that this connection's session
// holds the advisory lock key. It reports false without a round trip when
// the connection does not count the key as held.
func (db *DB) HoldsAdvisoryLock(ctx context.Context, key int64) (bool, error) {
	l, err := db.advisoryConn()
	if err != nil {
		return false, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return false, errLeaseConnClosed
	}
	if _, ok := l.held[key]; !ok {
		return false, nil
	}
	held, err := l.runLocked(ctx, advisoryLockHeldQuery, key)
	if err != nil {
		return false, err
	}
	if !held {
		delete(l.held, key)
	}
	return held, nil
}

// CheckLeaseConn runs a harmless statement on the lease connection, opening
// it when there is none. It answers "is there a usable session to take locks
// on" without touching any lock.
func (db *DB) CheckLeaseConn(ctx context.Context) error {
	l, err := db.advisoryConn()
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return errLeaseConnClosed
	}
	_, err = l.runLocked(ctx, "SELECT TRUE")
	return err
}

func (db *DB) advisoryConn() (*leaseConn, error) {
	if db == nil || db.lease == nil {
		return nil, errors.New("store: advisory locks need a PostgreSQL database opened through store.Open")
	}
	return db.lease, nil
}

// Close closes the application pool and the dedicated lease connection. It
// is terminal: the advisory-lock methods return an error afterwards instead
// of opening a new connection behind the caller's back.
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

// runLocked executes one boolean statement on the lease connection. The
// caller holds l.mu and has checked l.closed.
func (l *leaseConn) runLocked(ctx context.Context, query string, args ...any) (bool, error) {
	// The caller's budget covers its wait for l.mu. A context that ran out
	// while queueing never reached the server, so it is reported as it is:
	// ending the session here would drop the locks of every pass that holds
	// one on it, and each queued caller would then trigger a re-acquire round.
	if err := ctx.Err(); err != nil {
		return false, err
	}
	conn, err := l.pinnedLocked(ctx)
	if err != nil {
		return false, err
	}
	var result bool
	if err := conn.QueryRowContext(ctx, query, args...).Scan(&result); err != nil {
		if !leaseSessionSurvived(err) {
			l.discardLocked()
			return false, fmt.Errorf("%w: %w", ErrLeaseConnLost, err)
		}
		return false, err
	}
	return result, nil
}

// leaseSessionSurvived reports whether a failed statement left the session
// usable. Only a server error that rejected this one statement counts: its
// non-localized severity (protocol field V; PgError.Severity is localized and
// reads "FEHLER" on a German server) is ERROR, and its SQLSTATE class is none
// of connection, resource, operator-intervention, system, configuration or
// internal errors. A backend that was terminated, restarted, failed over or
// timed out answers the next statement with a FATAL (57P01 on PostgreSQL 16,
// where other versions drop the connection without a reply), and the session
// is gone with it. Any other error (transport failure, deadline, closed
// connection, a server that sent no severity) leaves the session in an unknown
// state.
func leaseSessionSurvived(err error) bool {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return false
	}
	if pgErr.SeverityUnlocalized != "ERROR" {
		return false
	}
	switch {
	case strings.HasPrefix(pgErr.Code, "08"), // connection exception
		strings.HasPrefix(pgErr.Code, "53"), // insufficient resources
		strings.HasPrefix(pgErr.Code, "57"), // operator intervention
		strings.HasPrefix(pgErr.Code, "58"), // system error
		strings.HasPrefix(pgErr.Code, "F0"), // configuration file error
		strings.HasPrefix(pgErr.Code, "XX"): // internal error
		return false
	}
	return true
}

// pinnedLocked returns the connection every advisory lock is taken on,
// opening the dedicated pool and its single connection on first use.
func (l *leaseConn) pinnedLocked(ctx context.Context) (*sql.Conn, error) {
	if l.conn != nil {
		return l.conn, nil
	}
	if len(l.held) != 0 {
		return nil, fmt.Errorf("%w: no session for %d held lock(s)", ErrLeaseConnLost, len(l.held))
	}
	if l.pool == nil {
		pool, err := sql.Open("pgx", l.dsn)
		if err != nil {
			return nil, fmt.Errorf("%w: open advisory-lock pool: %w", ErrLeaseConnLost, err)
		}
		pool.SetMaxOpenConns(1)
		pool.SetMaxIdleConns(1)
		l.pool = pool
	}
	conn, err := l.pool.Conn(ctx)
	if err != nil {
		return nil, fmt.Errorf("%w: open advisory-lock connection: %w", ErrLeaseConnLost, err)
	}
	l.conn = conn
	return conn, nil
}

// discardLocked ends the current session. driver.ErrBadConn makes
// database/sql close the backend instead of returning the connection to the
// pool. Every lock the session carried is released with it.
func (l *leaseConn) discardLocked() {
	if l.conn != nil {
		_ = l.conn.Raw(func(any) error { return driver.ErrBadConn })
		l.conn = nil
	}
	clear(l.held)
}

func (l *leaseConn) close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	var err error
	if l.conn != nil {
		err = l.conn.Close()
		l.conn = nil
	}
	if l.pool != nil {
		err = errors.Join(err, l.pool.Close())
		l.pool = nil
	}
	clear(l.held)
	return err
}
