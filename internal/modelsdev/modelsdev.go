package modelsdev

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"llmgate/internal/modelid"
)

const (
	DefaultURL       = "https://models.dev/api.json"
	defaultTTL       = 6 * time.Hour
	maxResponseBytes = 32 << 20
)

var providerAliases = map[string]string{
	"gemini":            "google",
	"together":          "togetherai",
	"fireworks":         "fireworks-ai",
	"glm":               "zhipuai",
	"vercel-ai-gateway": "vercel",
}

type Cost struct {
	Input      *float64 `json:"input"`
	Output     *float64 `json:"output"`
	CacheRead  *float64 `json:"cache_read"`
	CacheWrite *float64 `json:"cache_write"`
}

type Limit struct {
	Context int `json:"context"`
	Output  int `json:"output"`
}

type Modalities struct {
	Input []string `json:"input"`
}

type Model struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Reasoning  bool       `json:"reasoning"`
	ToolCall   bool       `json:"tool_call"`
	Cost       *Cost      `json:"cost"`
	Limit      Limit      `json:"limit"`
	Modalities Modalities `json:"modalities"`
}

type providerEntry struct {
	Models map[string]Model `json:"models"`
}

type providerIndex struct {
	models     map[string]Model
	normalized map[string]string
}

type snapshot struct {
	providers map[string]providerIndex
}

type Client struct {
	url       string
	http      *http.Client
	ttl       time.Duration
	mu        sync.Mutex
	snapshot  *snapshot
	fetchedAt time.Time
}

func NewClient(url string) *Client {
	if strings.TrimSpace(url) == "" {
		url = DefaultURL
	}
	return &Client{
		url:  url,
		http: &http.Client{Timeout: 30 * time.Second, CheckRedirect: checkRedirect},
		ttl:  defaultTTL,
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("modelsdev: stopped after 10 redirects")
	}
	if len(via) > 0 {
		origin := via[0].URL
		if !strings.EqualFold(req.URL.Scheme, origin.Scheme) || !strings.EqualFold(req.URL.Host, origin.Host) {
			return fmt.Errorf("modelsdev: refusing cross-origin redirect to %s", req.URL.Redacted())
		}
	}
	return nil
}

func (c *Client) Lookup(ctx context.Context, providerID string, modelIDs []string) (map[string]Model, error) {
	snap, err := c.load(ctx)
	if err != nil {
		return nil, err
	}
	apiID := providerID
	if alias, ok := providerAliases[providerID]; ok {
		apiID = alias
	}
	provider, ok := snap.providers[apiID]
	if !ok {
		return map[string]Model{}, nil
	}

	found := map[string]Model{}
	for _, id := range modelIDs {
		if model, ok := provider.models[id]; ok {
			found[id] = model
			continue
		}
		for _, candidate := range modelid.Candidates(id) {
			normalized := modelid.Normalize(candidate)
			if normalized == "" {
				continue
			}
			if key, ok := provider.normalized[normalized]; ok {
				found[id] = provider.models[key]
				break
			}
		}
	}
	return found, nil
}

func (c *Client) load(ctx context.Context) (*snapshot, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.snapshot != nil && time.Since(c.fetchedAt) < c.ttl {
		return c.snapshot, nil
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("User-Agent", "llmgate/0.1")

	response, err := c.http.Do(request)
	if err != nil {
		if c.snapshot != nil {
			return c.snapshot, nil
		}
		return nil, fmt.Errorf("fetch models.dev: %w", err)
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
	if err != nil {
		if c.snapshot != nil {
			return c.snapshot, nil
		}
		return nil, fmt.Errorf("read models.dev: %w", err)
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		if c.snapshot != nil {
			return c.snapshot, nil
		}
		return nil, fmt.Errorf("models.dev returned %d", response.StatusCode)
	}

	var providers map[string]providerEntry
	if err := json.Unmarshal(body, &providers); err != nil {
		if c.snapshot != nil {
			return c.snapshot, nil
		}
		return nil, fmt.Errorf("decode models.dev: %w", err)
	}

	snap := &snapshot{providers: make(map[string]providerIndex, len(providers))}
	for id, provider := range providers {
		index := providerIndex{
			models:     provider.Models,
			normalized: make(map[string]string, len(provider.Models)),
		}
		for key := range provider.Models {
			normalized := modelid.Normalize(key)
			if normalized == "" {
				continue
			}
			if normalized == key {
				index.normalized[key] = key
			}
		}
		for key := range provider.Models {
			normalized := modelid.Normalize(key)
			if normalized == "" {
				continue
			}
			if _, exists := index.normalized[normalized]; !exists {
				index.normalized[normalized] = key
			}
		}
		snap.providers[id] = index
	}
	c.snapshot = snap
	c.fetchedAt = time.Now()
	return snap, nil
}
