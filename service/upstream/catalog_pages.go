package upstream

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

const connectDiscoveryMaxBytes = 16 << 20

func discoverModelCatalog(client *http.Client, request *http.Request, format string) ([]string, Discovery, error) {
	names := []string{}
	remainingBytes := connectDiscoveryMaxBytes
	seenCursors := map[string]bool{}
	for page := 0; ; page++ {
		catalog, status, consumed, err := fetchConnectCatalog(client, request, remainingBytes)
		if err != nil {
			return nil, Discovery{}, err
		}
		if status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusNotImplemented {
			if page == 0 {
				return nil, Discovery{}, errCatalogUnserved
			}
			return nil, Discovery{}, connectDiscoveryError("Upstream model pagination failed")
		}
		remainingBytes -= consumed
		if format == "gemini" || format == "ollama" {
			if catalog.Models == nil {
				return nil, Discovery{}, connectDiscoveryError("Upstream returned an invalid model catalog")
			}
			for _, model := range *catalog.Models {
				name := model.Name
				if name == "" && format == "ollama" {
					name = model.Model
				}
				if format == "gemini" {
					name = strings.TrimPrefix(name, "models/")
				}
				names = append(names, name)
			}
		} else {
			if catalog.Data == nil {
				return nil, Discovery{}, connectDiscoveryError("Upstream returned an invalid model catalog")
			}
			for _, model := range *catalog.Data {
				names = append(names, model.ID)
			}
		}
		if len(names) > connectDiscoveryMaxModels {
			return nil, Discovery{}, connectDiscoveryError("Upstream model catalog exceeds the 10000 model limit")
		}
		if !catalog.HasMore && catalog.NextPageToken == "" {
			break
		}
		cursor, field := "", ""
		if format == "gemini" && catalog.NextPageToken != "" && !catalog.HasMore {
			cursor, field = catalog.NextPageToken, "pageToken"
		}
		if format == "anthropic" && catalog.HasMore && catalog.NextPageToken == "" {
			cursor, field = catalog.LastID, "after_id"
		}
		if cursor == "" || len(cursor) > 4096 || seenCursors[cursor] || page >= 99 {
			return nil, Discovery{}, connectDiscoveryError("Upstream returned unsupported or repeated model pagination")
		}
		seenCursors[cursor] = true
		// Only the cursor changes. Upstream metadata can never supply a new
		// origin or path to receive this connection's credential.
		query := request.URL.Query()
		query.Set(field, cursor)
		request.URL.RawQuery = query.Encode()
	}
	models, err := normalizeConnectModels(names)
	if err != nil {
		return nil, Discovery{}, err
	}
	if len(models) == 0 {
		return models, Discovery{Status: "empty", Message: "Upstream returned an empty model catalog"}, nil
	}
	return models, Discovery{Status: "discovered"}, nil
}

type connectModelCatalog struct {
	HasMore       bool   `json:"has_more"`
	LastID        string `json:"last_id"`
	NextPageToken string `json:"nextPageToken"`
	Data          *[]struct {
		ID string `json:"id"`
	} `json:"data"`
	Models *[]struct {
		Name  string `json:"name"`
		Model string `json:"model"`
	} `json:"models"`
}

func fetchConnectCatalog(client *http.Client, request *http.Request, remainingBytes int) (connectModelCatalog, int, int, error) {
	var catalog connectModelCatalog
	response, err := client.Do(request)
	if err != nil {
		return catalog, 0, 0, connectDiscoveryError("Could not fetch upstream models; check the address and proxy settings")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return catalog, 0, 0, invalid("Upstream rejected the credential; check its permissions")
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return catalog, response.StatusCode, 0, nil
	}
	if response.StatusCode != http.StatusOK {
		return catalog, 0, 0, connectDiscoveryError("Upstream model discovery failed")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, int64(remainingBytes)+1))
	if err != nil {
		return catalog, 0, 0, connectDiscoveryError("Could not read the upstream model catalog")
	}
	if len(body) > remainingBytes {
		return catalog, 0, 0, connectDiscoveryError("Upstream model catalog exceeds the response size limit")
	}
	if json.Unmarshal(body, &catalog) != nil {
		return catalog, 0, 0, connectDiscoveryError("Upstream returned an invalid model catalog")
	}
	return catalog, response.StatusCode, len(body), nil
}
