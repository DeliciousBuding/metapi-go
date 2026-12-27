package store

// InsertAccountToken creates a token on a DB or Tx. On a TS takeover DB
// the column default (1) may already be stale. Read the owner's generation
// in the INSERT itself, never rewriting an existing binding.
func InsertAccountToken(db columnQueryer, token AccountToken) (int64, error) {
	hasRevision, err := columnExists(db, "account_tokens", "account_identity_revision")
	if err != nil {
		return 0, err
	}
	fields := "account_id, name, token, token_group, value_status, source, enabled, is_default, created_at, updated_at"
	values := "a.id, ?, ?, ?, ?, ?, ?, ?, ?, ?"
	where := "a.id = ?"
	if hasRevision {
		fields += ", account_identity_revision"
		values += ", a.identity_revision"
		where += " AND a.identity_revision > 0"
	}
	var id int64
	err = db.QueryRow("INSERT INTO account_tokens ("+fields+") SELECT "+values+" FROM accounts a WHERE "+where+" RETURNING id",
		token.Name, token.Token, token.TokenGroup, token.ValueStatus, token.Source,
		token.Enabled, token.IsDefault, token.CreatedAt, token.UpdatedAt, token.AccountID).Scan(&id)
	return id, err
}
