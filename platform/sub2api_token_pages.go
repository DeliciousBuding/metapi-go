package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

const (
	sub2apiKeysPath    = "/api/v1/keys"
	sub2apiAltKeysPath = "/api/v1/api-keys"
)

type sub2apiKeyListing struct {
	endpoint string
	items    []sub2apiKeyItem
	complete bool
}

type sub2apiKeyPagination struct {
	total, size, pages int
}

func (s *Sub2ApiAdapter) listAPIKeys(ctx context.Context, baseURL, accessToken string, proxy *ProxyConfig) (sub2apiKeyListing, error) {
	headers := authBearerHeaders(accessToken)
	fetch := func(endpoint string, page int) (map[string]any, error) {
		path := fmt.Sprintf("%s?page=%d&page_size=%d", endpoint, page, UpstreamTokenListPageLimit)
		resp, err := fetchJSON(ctx, baseURL+path, http.MethodGet, nil, headers, proxy)
		if err != nil {
			return nil, err
		}
		return resp, s.parseSub2ApiEnvelope(resp, path)
	}

	// These are version alternatives. Once a list starts, a later failure
	// must invalidate that snapshot, even if the other route would answer.
	listing := sub2apiKeyListing{endpoint: sub2apiKeysPath}
	seenIDs := make(map[int]bool)
	seenKeys := make(map[string]bool)
	decodedBytes := 0
	var first sub2apiKeyPagination
	for page := 1; page == 1 || page <= first.pages; page++ {
		resp, err := fetch(listing.endpoint, page)
		if page == 1 && err != nil && ctx.Err() == nil {
			listing.endpoint = sub2apiAltKeysPath
			resp, err = fetch(listing.endpoint, page)
		}
		if err != nil {
			return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d: %w", page, err)
		}
		rows, meta, err := sub2apiKeyPage(resp, page)
		// Preserve the legacy empty-list fallback. Only a proven zero
		// total rules out keys on the alternate version's path.
		if err == nil && page == 1 && listing.endpoint == sub2apiKeysPath && meta.total < 0 && len(rows) == 0 {
			if alt, fetchErr := fetch(sub2apiAltKeysPath, page); fetchErr == nil {
				listing.endpoint = sub2apiAltKeysPath
				rows, meta, err = sub2apiKeyPage(alt, page)
			} else if ctx.Err() != nil {
				return sub2apiKeyListing{}, ctx.Err()
			}
		}
		if err != nil {
			return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d: %w", page, err)
		}
		if page == 1 {
			first = meta
		} else if meta != first {
			return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d: pagination changed", page)
		}

		if len(rows) > newAPITokenListMaxItems-len(listing.items) {
			return sub2apiKeyListing{}, fmt.Errorf("list upstream keys: item count exceeds limit %d", newAPITokenListMaxItems)
		}
		b, err := json.Marshal(rows)
		if err != nil {
			return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d: measure decoded items: %w", page, err)
		}
		decodedBytes += len(b)
		if decodedBytes > newAPITokenListMaxDecodedBytes {
			return sub2apiKeyListing{}, fmt.Errorf("list upstream keys: decoded items exceed limit %d bytes", newAPITokenListMaxDecodedBytes)
		}

		for i, row := range rows {
			m, ok := row.(map[string]any)
			if !ok {
				return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d: item %d is not an object", page, i+1)
			}
			item, err := parseSub2APIKey(m)
			if err != nil {
				return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d item %d: %w", page, i+1, err)
			}
			if seenIDs[item.id] || seenKeys[item.Key] {
				return sub2apiKeyListing{}, fmt.Errorf("list upstream keys page %d: duplicate key or id", page)
			}
			seenIDs[item.id], seenKeys[item.Key] = true, true
			listing.items = append(listing.items, item)
		}
	}
	listing.complete = len(listing.items) == first.total
	return listing, nil
}

// Legacy responses use either a flat array or one of three collection names.
// A missing total permits synchronization but never proves absence.
func sub2apiKeyPage(resp map[string]any, page int) ([]any, sub2apiKeyPagination, error) {
	data, _ := getMap(resp, "data")
	rows, ok := resp["data"].([]any)
	if !ok {
		for _, key := range []string{"items", "list", "data"} {
			if rows, ok = data[key].([]any); ok {
				break
			}
		}
	}
	meta := sub2apiKeyPagination{total: -1, size: UpstreamTokenListPageLimit, pages: -1}
	if !ok {
		return nil, meta, fmt.Errorf("missing key collection")
	}
	for _, field := range []string{"total", "page", "page_size", "pages"} {
		value, exists := data[field]
		if !exists {
			value, exists = resp[field]
		}
		if !exists {
			continue
		}
		n, ok := value.(float64)
		if !ok || n < 0 || n != float64(int(n)) {
			return nil, meta, fmt.Errorf("invalid %s", field)
		}
		if outer, exists := resp[field]; exists && outer != n {
			return nil, meta, fmt.Errorf("conflicting %s", field)
		}
		switch field {
		case "total":
			meta.total = int(n)
		case "page_size":
			meta.size = int(n)
		case "pages":
			meta.pages = int(n)
		case "page":
			if int(n) != page {
				return nil, meta, fmt.Errorf("unexpected page number")
			}
		}
	}
	if meta.size < 1 || meta.size > UpstreamTokenListPageLimit {
		return nil, meta, fmt.Errorf("invalid page size")
	}
	if meta.total > newAPITokenListMaxItems {
		return nil, meta, fmt.Errorf("total exceeds limit %d", newAPITokenListMaxItems)
	}
	if meta.total >= 0 {
		pages := (meta.total + meta.size - 1) / meta.size
		if meta.pages >= 0 && meta.pages != pages && !(meta.total == 0 && meta.pages == 1) {
			return nil, meta, fmt.Errorf("page count disagrees with total")
		}
		meta.pages = pages
		if len(rows) != min(meta.size, meta.total-(page-1)*meta.size) {
			return nil, meta, fmt.Errorf("page length disagrees with total %d", meta.total)
		}
	} else if meta.pages >= 0 {
		switch {
		case meta.pages == 0 && len(rows) != 0, meta.pages > 1 && len(rows) == 0:
			return nil, meta, fmt.Errorf("empty page disagrees with page count")
		case len(rows) > meta.size, page < meta.pages && len(rows) < meta.size:
			return nil, meta, fmt.Errorf("page length disagrees with page size")
		}
	}
	if meta.pages > newAPITokenListMaxPages {
		return nil, meta, fmt.Errorf("page count exceeds limit %d", newAPITokenListMaxPages)
	}
	meta.pages = max(1, meta.pages)
	return rows, meta, nil
}
