package store

import (
	"database/sql"
	"testing"

	"github.com/jmoiron/sqlx"
)

func TestUnavailablePool(t *testing.T) {
	for name, db := range map[string]*DB{
		"nil receiver": nil,
		"nil sqlx DB":  {},
		"nil sql DB":   {DB: &sqlx.DB{}},
	} {
		t.Run(name, func(t *testing.T) {
			if stats, ok := db.PoolStats(); ok || stats != (sql.DBStats{}) {
				t.Errorf("PoolStats() = (%+v, %t), want zero stats and false", stats, ok)
			}
			if conn, err := db.Conn(t.Context()); conn != nil || err == nil {
				t.Errorf("Conn() = (%v, %v), want nil connection and an error", conn, err)
			}
		})
	}
}
