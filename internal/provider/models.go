package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const maxModelsResponseBytes = 8 << 20

type modelsPayload struct {
	Data []struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
	} `json:"data"`
	Models []struct {
		Name        string `json:"name"`
		DisplayName string `json:"displayName"`
	} `json:"models"`
}

func ModelsURL(p Provider) (string, error) {
	raw := strings.TrimSpace(p.BaseURL)
	if raw == "" {
		return "", fmt.Errorf("provider %q has no base URL", p.ID)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("invalid base URL: %w", err)
	}
	path := strings.TrimRight(parsed.Path, "/")
	switch {
	case strings.HasSuffix(path, "/chat/completions"):
		path = strings.TrimSuffix(path, "/chat/completions") + "/models"
	case strings.HasSuffix(path, "/messages"):
		path = strings.TrimSuffix(path, "/messages") + "/models"
	case strings.HasSuffix(path, "/responses"):
		path = strings.TrimSuffix(path, "/responses") + "/models"
	case strings.HasSuffix(path, "/models"):
	default:
		path += "/models"
	}
	parsed.Path = path
	parsed.RawQuery = ""
	if strings.Contains(parsed.Host, "generativelanguage.googleapis.com") {
		query := parsed.Query()
		query.Set("pageSize", "1000")
		parsed.RawQuery = query.Encode()
	}
	return parsed.String(), nil
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("provider: stopped after 10 redirects")
	}
	if len(via) > 0 {
		origin := via[0].URL
		if !strings.EqualFold(req.URL.Scheme, origin.Scheme) || !strings.EqualFold(req.URL.Host, origin.Host) {
			return fmt.Errorf("provider: refusing cross-origin redirect to %s", req.URL.Redacted())
		}
	}
	return nil
}

func FetchModels(ctx context.Context, p Provider, apiKey string) ([]Model, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, fmt.Errorf("provider %q has no API key", p.ID)
	}
	endpoint, err := ModelsURL(p)
	if err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	for name, value := range p.Headers {
		request.Header.Set(name, value)
	}
	header := p.Auth.Header
	if header == "" {
		header = "Authorization"
	}
	switch strings.ToLower(p.Auth.Scheme) {
	case "raw":
		request.Header.Set(header, apiKey)
	default:
		request.Header.Set(header, "Bearer "+apiKey)
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "llmgate/0.1")

	client := &http.Client{Timeout: 20 * time.Second, CheckRedirect: checkRedirect}
	response, err := client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("fetch models from %s: %w", endpoint, err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxModelsResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read models response: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return nil, fmt.Errorf("models endpoint returned %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}

	var payload modelsPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("decode models response: %w", err)
	}

	fetched := make([]Model, 0, len(payload.Data)+len(payload.Models))
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" {
			fetched = append(fetched, Model{ID: id, Name: displayName(item.DisplayName, id), Kind: "llm"})
		}
	}
	for _, item := range payload.Models {
		id := strings.TrimPrefix(strings.TrimSpace(item.Name), "models/")
		if id != "" {
			fetched = append(fetched, Model{ID: id, Name: displayName(item.DisplayName, id), Kind: "llm"})
		}
	}
	if len(fetched) == 0 {
		return nil, fmt.Errorf("models endpoint returned no models")
	}

	seen := map[string]bool{}
	unique := fetched[:0]
	for _, model := range fetched {
		if seen[model.ID] {
			continue
		}
		seen[model.ID] = true
		unique = append(unique, model)
	}
	sort.Slice(unique, func(i, j int) bool { return unique[i].ID < unique[j].ID })
	return unique, nil
}

func displayName(display, fallback string) string {
	if strings.TrimSpace(display) == "" {
		return fallback
	}
	return display
}
