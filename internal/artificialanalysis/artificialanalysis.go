package artificialanalysis

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"llmgate/internal/modelid"
)

const (
	DefaultBaseURL   = "https://artificialanalysis.ai/api/v2"
	defaultTTL       = 24 * time.Hour
	maxPages         = 10
	maxResponseBytes = 16 << 20
)

var (
	dateSuffix    = regexp.MustCompile(`(?:-|\s)20\d{6}$|(?:-|\s)20\d{2}[- ]\d{2}[- ]\d{2}$`)
	parenthetical = regexp.MustCompile(`\([^)]*\)`)
	versionP      = regexp.MustCompile(`v(\d+)p(\d+)`)
	dateToken     = regexp.MustCompile(`^20\d{6}$`)
	separators    = strings.NewReplacer(".", " ", "_", " ", "/", " ", "-", " ", ":", " ", "·", " ")
	stopwords     = map[string]bool{
		"latest": true, "instruct": true, "turbo": true, "preview": true, "experimental": true, "exp": true,
	}
)

type Score struct {
	IntelligenceIndex *float64
	OutputSpeed       *float64
}

type record struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Slug    string `json:"slug"`
	Creator struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"model_creator"`
	Evaluations struct {
		IntelligenceIndex *float64 `json:"artificial_analysis_intelligence_index"`
	} `json:"evaluations"`
	Performance struct {
		OutputSpeed *float64 `json:"median_output_tokens_per_second"`
	} `json:"performance"`
}

type page struct {
	Pagination struct {
		Page       int  `json:"page"`
		TotalPages int  `json:"total_pages"`
		HasMore    bool `json:"has_more"`
	} `json:"pagination"`
	Data []record `json:"data"`
}

type candidate struct {
	score    Score
	priority int
	paren    bool
}

type lookupIndex struct {
	ordered map[string]candidate
	bag     map[string]candidate
}

type Client struct {
	apiKey    string
	baseURL   string
	http      *http.Client
	ttl       time.Duration
	mu        sync.Mutex
	index     *lookupIndex
	fetchedAt time.Time
}

func NewClient(apiKey, baseURL string) *Client {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		apiKey:  strings.TrimSpace(apiKey),
		baseURL: strings.TrimRight(baseURL, "/"),
		http:    &http.Client{Timeout: 30 * time.Second, CheckRedirect: checkRedirect},
		ttl:     defaultTTL,
	}
}

func checkRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("artificialanalysis: stopped after 10 redirects")
	}
	if len(via) > 0 {
		origin := via[0].URL
		if !strings.EqualFold(req.URL.Scheme, origin.Scheme) || !strings.EqualFold(req.URL.Host, origin.Host) {
			return fmt.Errorf("artificialanalysis: refusing cross-origin redirect to %s", req.URL.Redacted())
		}
	}
	return nil
}

func (c *Client) Enabled() bool {
	return c != nil && c.apiKey != ""
}

func (c *Client) Lookup(ctx context.Context, modelIDs []string) (map[string]Score, error) {
	if !c.Enabled() || len(modelIDs) == 0 {
		return map[string]Score{}, nil
	}
	index, err := c.load(ctx)
	if err != nil {
		return nil, err
	}

	found := map[string]Score{}
	for _, id := range modelIDs {
		for _, option := range modelid.Candidates(id) {
			ordered, bag := normalize(option)
			if ordered == "" {
				continue
			}
			if entry, ok := index.ordered[ordered]; ok {
				found[id] = entry.score
				break
			}
			if entry, ok := index.bag[bag]; ok {
				found[id] = entry.score
				break
			}
		}
	}
	return found, nil
}

func (c *Client) load(ctx context.Context) (*lookupIndex, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.index != nil && time.Since(c.fetchedAt) < c.ttl {
		return c.index, nil
	}

	index, err := c.fetch(ctx)
	if err != nil {
		if c.index != nil {
			return c.index, nil
		}
		return nil, err
	}
	c.index = index
	c.fetchedAt = time.Now()
	return index, nil
}

func (c *Client) fetch(ctx context.Context) (*lookupIndex, error) {
	index := &lookupIndex{
		ordered: map[string]candidate{},
		bag:     map[string]candidate{},
	}

	for number := 1; number <= maxPages; number++ {
		url := fmt.Sprintf("%s/language/models/free?page=%d", c.baseURL, number)
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		request.Header.Set("Accept", "application/json")
		request.Header.Set("x-api-key", c.apiKey)
		request.Header.Set("User-Agent", "llmgate/0.1")

		response, err := c.http.Do(request)
		if err != nil {
			return nil, fmt.Errorf("fetch artificial analysis: %w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes))
		response.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read artificial analysis: %w", readErr)
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return nil, fmt.Errorf("artificial analysis returned %d", response.StatusCode)
		}

		var payload page
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("decode artificial analysis: %w", err)
		}
		for _, item := range payload.Data {
			add(index, item)
		}
		if len(payload.Data) == 0 {
			break
		}
		if payload.Pagination.TotalPages > 0 {
			if number >= payload.Pagination.TotalPages {
				break
			}
			continue
		}
		if !payload.Pagination.HasMore {
			break
		}
	}
	return index, nil
}

func add(index *lookupIndex, item record) {
	score := Score{
		IntelligenceIndex: item.Evaluations.IntelligenceIndex,
		OutputSpeed:       item.Performance.OutputSpeed,
	}
	if score.IntelligenceIndex == nil && score.OutputSpeed == nil {
		return
	}

	displayName := strings.TrimSpace(item.Name)
	hasParen := strings.Contains(displayName, "(")
	keys := []struct {
		value    string
		priority int
	}{
		{item.Slug, 4},
		{item.ID, 4},
	}
	if !hasParen {
		keys = append(keys,
			struct {
				value    string
				priority int
			}{displayName, 3},
			struct {
				value    string
				priority int
			}{strings.TrimSpace(item.Creator.Name) + " " + displayName, 2},
		)
	}

	for _, key := range keys {
		ordered, bag := normalize(key.value)
		if ordered == "" {
			continue
		}
		put(index.ordered, ordered, candidate{score: score, priority: key.priority, paren: hasParen})
		put(index.bag, bag, candidate{score: score, priority: key.priority, paren: hasParen})
	}
}

func put(target map[string]candidate, key string, value candidate) {
	existing, ok := target[key]
	if !ok {
		target[key] = value
		return
	}
	if value.priority > existing.priority {
		target[key] = value
		return
	}
	if value.priority == existing.priority && existing.paren && !value.paren {
		target[key] = value
	}
}

func normalize(value string) (string, string) {
	value = strings.ToLower(strings.TrimSpace(value))
	value = parenthetical.ReplaceAllString(value, " ")
	value = dateSuffix.ReplaceAllString(value, "")
	value = versionP.ReplaceAllString(value, "$1 $2")
	value = separators.Replace(value)

	tokens := make([]string, 0, 8)
	for _, token := range strings.Fields(value) {
		if stopwords[token] || dateToken.MatchString(token) {
			continue
		}
		tokens = append(tokens, token)
	}
	ordered := strings.Join(tokens, "-")
	sorted := append([]string(nil), tokens...)
	sort.Strings(sorted)
	return ordered, strings.Join(sorted, "-")
}
