package admin

import (
	"net/http"
	"sort"
	"strings"

	"github.com/deliciousbuding/metapi-go/app"
	"github.com/deliciousbuding/metapi-go/config"
	"github.com/deliciousbuding/metapi-go/platform"
	"github.com/deliciousbuding/metapi-go/service"
	"github.com/deliciousbuding/metapi-go/service/pricing"
)

type currentPrice struct {
	AccountID int64                  `json:"accountId"`
	SiteName  string                 `json:"siteName"`
	Username  string                 `json:"username"`
	Model     string                 `json:"model"`
	FetchedAt string                 `json:"fetchedAt"`
	LastError string                 `json:"lastError"`
	Pricing   platform.ModelPrice    `json:"pricing"`
	Groups    []pricing.GroupPrice   `json:"groups"`
	Official  *pricing.OfficialPrice `json:"official"`
}

type currentPricePage struct {
	Page        int `json:"page"`
	PageSize    int `json:"pageSize"`
	TotalModels int `json:"totalModels"`
}

func (h *statsHandler) currentPriceComparison(r *http.Request, query string, exact bool) ([]service.CurrentAccountPricing, []currentPrice, currentPricePage, error) {
	page := currentPricePage{Page: config.ClampInt(getQueryInt(r, "pricePage", 1), 1, 1_000_000), PageSize: config.ClampInt(getQueryInt(r, "pricePageSize", 10), 1, 50)}
	accounts, err := service.ListCurrentAccountPricing(r.Context(), h.db, nil, "")
	if err != nil {
		return nil, nil, page, err
	}
	items := make([]currentPrice, 0)
	names := map[string]string{}
	for _, account := range accounts {
		if account.Pricing == nil {
			continue
		}
		for _, model := range account.Pricing.Models {
			if pricing.MatchesModel(model.Model, query, exact) {
				names[strings.ToLower(model.Model)] = model.Model
			}
		}
	}
	models := make([]string, 0, len(names))
	for key := range names {
		models = append(models, key)
	}
	sort.Strings(models)
	page.TotalModels = len(models)
	pages := max(1, (len(models)+page.PageSize-1)/page.PageSize)
	page.Page = min(page.Page, pages)
	start := min((page.Page-1)*page.PageSize, len(models))
	selected := map[string]bool{}
	for _, name := range models[start:min(start+page.PageSize, len(models))] {
		selected[name] = true
	}
	for _, account := range accounts {
		if account.Pricing == nil {
			continue
		}
		for _, m := range account.Pricing.Models {
			if !selected[strings.ToLower(m.Model)] {
				continue
			}
			var official *pricing.OfficialPrice
			if manager := app.CatalogManager(); manager != nil {
				official = pricing.OfficialPriceFor(manager.Snapshot(), m.Model)
			}
			items = append(items, currentPrice{AccountID: account.AccountID, SiteName: account.SiteName, Username: account.Username, Model: m.Model, FetchedAt: account.FetchedAt, LastError: account.LastError, Pricing: m, Official: official, Groups: pricing.GroupPrices(m, *account.Pricing, official)})
		}
	}
	return accounts, items, page, nil
}
