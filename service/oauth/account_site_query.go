package oauth

import (
	"context"
	"fmt"

	"github.com/deliciousbuding/metapi-go/store"
)

type oauthAccountSiteRow struct {
	store.Account
	SiteName     string `db:"site_name"`
	SiteURL      string `db:"site_url"`
	SitePlatform string `db:"site_platform"`
	SiteStatus   string `db:"site_status"`
}

func selectOAuthAccountSiteRows(ctx context.Context, db *store.DB, suffix string, args ...any) ([]oauthAccountSiteRow, error) {
	if db == nil {
		return nil, fmt.Errorf("database not initialized")
	}
	query := `SELECT ` + store.AccountSelectColumns + `,
			s.name AS site_name, s.url AS site_url,
			s.platform AS site_platform, s.status AS site_status
		FROM accounts a
		INNER JOIN sites s ON a.site_id = s.id
		WHERE a.oauth_provider IS NOT NULL AND a.oauth_provider != ''`
	if suffix != "" {
		query += " " + suffix
	}
	var rows []oauthAccountSiteRow
	if err := db.SelectContext(ctx, &rows, query, args...); err != nil {
		return nil, err
	}
	return rows, nil
}

// OAuthRefreshCandidate contains only the state the scheduler needs while
// keeping SQL ownership inside the OAuth service.
type OAuthRefreshCandidate struct {
	Account    store.Account
	SiteStatus string
}

// ListOAuthRefreshCandidates returns all OAuth accounts and their parent-site
// status using the same explicit projection as the admin connection list.
func ListOAuthRefreshCandidates(db *store.DB) ([]OAuthRefreshCandidate, error) {
	return ListOAuthRefreshCandidatesContext(context.Background(), db)
}

func ListOAuthRefreshCandidatesContext(ctx context.Context, db *store.DB) ([]OAuthRefreshCandidate, error) {
	rows, err := selectOAuthAccountSiteRows(ctx, db, "")
	if err != nil {
		return nil, err
	}
	candidates := make([]OAuthRefreshCandidate, 0, len(rows))
	for _, row := range rows {
		candidates = append(candidates, OAuthRefreshCandidate{
			Account:    row.Account,
			SiteStatus: row.SiteStatus,
		})
	}
	return candidates, nil
}
