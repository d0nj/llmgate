package gateway

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"llmgate/internal/auth"
	"llmgate/internal/catalog"
	"llmgate/internal/combo"
	"llmgate/internal/executor"
	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/translate"
	"llmgate/internal/types"
)

type Gateway struct {
	cfg            *Config
	registry       *provider.Registry
	accounts       *auth.Store
	store          *store.Store
	translator     *translate.Translator
	upstream       *executor.Executor
	catalog        *catalog.Catalog
	comboPos       sync.Map
	healthMu       sync.Mutex
	health         map[string]*routeHealth
	quotaMu        sync.Mutex
	quota          map[int64]*quotaState
	settingsMu     sync.Mutex
	settingsCache  gatewaySettings
	settingsLoaded time.Time
}

var (
	defaultOnce    sync.Once
	defaultGateway *Gateway
	defaultErr     error
)

func Handler() http.Handler {
	defaultOnce.Do(func() {
		defaultGateway, defaultErr = NewFromDatabase()
	})
	if defaultErr != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeError(w, http.StatusInternalServerError, "gateway configuration error: "+defaultErr.Error(), types.FormatOpenAI)
		})
	}
	return defaultGateway
}

func NewFromDatabase() (*Gateway, error) {
	path := os.Getenv("GATEWAY_DB")
	if path == "" {
		path = filepath.Join("data", "llmgate.db")
	}
	st, err := store.Open(path)
	if err != nil {
		return nil, err
	}
	if _, err := st.EnsureSessionSecret(context.Background()); err != nil {
		return nil, err
	}
	gateway := newGateway(&Config{Providers: map[string][]string{}}, nil, st)
	go startUsageRetention(gateway)
	return gateway, nil
}

func (g *Gateway) registryFor(ctx context.Context) (*provider.Registry, error) {
	if g.store != nil {
		return g.store.Registry(ctx)
	}
	if g.registry != nil {
		return g.registry, nil
	}
	return provider.NewRegistry(nil), nil
}

func New(cfg *Config, registry *provider.Registry) *Gateway {
	return newGateway(cfg, registry, nil)
}

func newGateway(cfg *Config, registry *provider.Registry, st *store.Store) *Gateway {
	if cfg.Aliases == nil {
		cfg.Aliases = map[string]string{}
	}
	if cfg.Combos == nil {
		cfg.Combos = map[string]combo.Combo{}
	}
	if cfg.Providers == nil {
		cfg.Providers = map[string][]string{}
	}
	return &Gateway{
		cfg:           cfg,
		registry:      registry,
		accounts:      auth.NewStore(cfg.Providers),
		store:         st,
		translator:    translate.New(),
		upstream:      executor.New(executor.Config{}),
		catalog:       newCatalog(st),
		health:        map[string]*routeHealth{},
		settingsCache: defaultGatewaySettings(),
	}
}

type trackedResponseWriter struct {
	http.ResponseWriter
	wroteHeader bool
}

func (w *trackedResponseWriter) WriteHeader(status int) {
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *trackedResponseWriter) Write(data []byte) (int, error) {
	w.wroteHeader = true
	return w.ResponseWriter.Write(data)
}

func (w *trackedResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

func (w *trackedResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (g *Gateway) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	tracked := &trackedResponseWriter{ResponseWriter: w}
	w = tracked
	setCORS(w, r, g.currentSettings().CORSOrigins)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			log.Printf("gateway panic: %v", recovered)
			if !tracked.wroteHeader {
				writeError(w, http.StatusInternalServerError, "internal gateway error", types.FormatOpenAI)
			}
		}
	}()

	path := strings.TrimSuffix(r.URL.Path, "/")
	if path == "" {
		path = "/"
	}

	switch {
	case path == "/admin":
		g.handleAdmin(w, r)
	case path == "/health":
		g.handleHealth(w, r)
	case path == "/v1/models":
		g.handleModels(w, r)
	case strings.HasPrefix(path, "/v1/models/"):
		g.handleModel(w, r, strings.TrimPrefix(path, "/v1/models/"))
	case path == "/v1/chat/completions" && r.Method == http.MethodPost:
		g.handleChat(w, r, types.FormatOpenAI)
	case path == "/v1/messages" && r.Method == http.MethodPost:
		g.handleChat(w, r, types.FormatClaude)
	case path == "/v1/messages/count_tokens" && r.Method == http.MethodPost:
		g.handleCountTokens(w, r)
	case path == "/v1/responses" && r.Method == http.MethodPost:
		g.handleChat(w, r, types.FormatOpenAIResponses)
	default:
		writeError(w, http.StatusNotFound, "not found", types.FormatOpenAI)
	}
}

func (g *Gateway) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", types.FormatOpenAI)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (g *Gateway) handleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", types.FormatOpenAI)
		return
	}
	if !g.authorizeClient(w, r) {
		return
	}
	if id := strings.TrimSpace(r.URL.Query().Get("id")); id != "" {
		g.writeModel(w, r, id)
		return
	}
	registry, err := g.registryFor(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), types.FormatOpenAI)
		return
	}
	models := registry.List()
	for name := range g.combos(r.Context()) {
		models = append(models, provider.ModelInfo{ID: name, Object: "model", OwnedBy: "combo", Provider: "combo"})
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })

	data := make([]map[string]any, 0, len(models))
	for _, model := range models {
		data = append(data, map[string]any{
			"id":       model.ID,
			"object":   "model",
			"created":  0,
			"owned_by": model.OwnedBy,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"object": "list", "data": data})
}

func (g *Gateway) handleModel(w http.ResponseWriter, r *http.Request, id string) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", types.FormatOpenAI)
		return
	}
	if !g.authorizeClient(w, r) {
		return
	}
	g.writeModel(w, r, id)
}

func (g *Gateway) writeModel(w http.ResponseWriter, r *http.Request, id string) {
	if _, ok := g.combos(r.Context())[id]; ok {
		writeJSON(w, http.StatusOK, map[string]any{"id": id, "object": "model", "created": 0, "owned_by": "combo"})
		return
	}
	registry, err := g.registryFor(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error(), types.FormatOpenAI)
		return
	}
	prefix, model, found := strings.Cut(id, "/")
	if found {
		if p := registry.Provider(prefix); p != nil {
			id = p.ID + "/" + model
		}
	}
	for _, info := range registry.List() {
		if info.ID == id {
			writeJSON(w, http.StatusOK, map[string]any{"id": info.ID, "object": "model", "created": 0, "owned_by": info.OwnedBy})
			return
		}
	}
	writeError(w, http.StatusNotFound, "model not found", types.FormatOpenAI)
}

func (g *Gateway) handleCountTokens(w http.ResponseWriter, r *http.Request) {
	if !g.authorizeClient(w, r) {
		return
	}
	body, err := readJSONBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), types.FormatClaude)
		return
	}
	encoded, _ := json.Marshal(body)
	tokens := len(encoded) / 4
	if tokens < 1 {
		tokens = 1
	}
	writeJSON(w, http.StatusOK, map[string]any{"input_tokens": tokens})
}

func (g *Gateway) aliases(ctx context.Context) map[string]string {
	if g.store != nil {
		if aliases, err := g.store.Aliases(ctx); err == nil {
			return aliases
		}
	}
	return g.cfg.Aliases
}

func (g *Gateway) combos(ctx context.Context) map[string]combo.Combo {
	if g.store != nil {
		if combos, err := g.store.Combos(ctx); err == nil {
			return combos
		}
	}
	return g.cfg.Combos
}

func (g *Gateway) providerKeyCount(ctx context.Context, providerID string) (int, error) {
	if g.store != nil {
		return g.store.ProviderKeyCount(ctx, providerID)
	}
	count := len(g.cfg.Providers[providerID])
	if count == 0 {
		return 0, errNoProviderKeys(providerID)
	}
	return count, nil
}

type upstreamAccount struct {
	ID  string
	Key string
}

func (g *Gateway) acquireAccount(ctx context.Context, providerID, affinity string, exclude map[string]bool) (upstreamAccount, error) {
	if g.store != nil {
		account, err := g.store.AcquireFor(ctx, providerID, affinity, exclude)
		if err != nil {
			return upstreamAccount{}, err
		}
		return upstreamAccount{ID: strconv.FormatInt(account.ID, 10), Key: account.Key}, nil
	}
	account, err := g.accounts.AcquireFor(providerID, affinity, exclude)
	if err != nil {
		return upstreamAccount{}, err
	}
	return upstreamAccount{ID: account.ID, Key: account.Key}, nil
}

func (g *Gateway) coolAccount(ctx context.Context, providerID, accountID string, cooldown time.Duration, backoff bool) {
	if g.store != nil {
		id, err := strconv.ParseInt(accountID, 10, 64)
		if err == nil {
			g.store.Cool(ctx, providerID, id, cooldown, backoff)
		}
		return
	}
	g.accounts.Cool(providerID, accountID, cooldown, backoff)
}

func (g *Gateway) succeedAccount(ctx context.Context, providerID, accountID string) {
	if g.store != nil {
		id, err := strconv.ParseInt(accountID, 10, 64)
		if err == nil {
			g.store.Succeed(ctx, providerID, id)
		}
		return
	}
	g.accounts.Succeed(providerID, accountID)
}

func bearerToken(r *http.Request) string {
	header := r.Header.Get("Authorization")
	if after, found := strings.CutPrefix(header, "Bearer "); found {
		return strings.TrimSpace(after)
	}
	return strings.TrimSpace(r.Header.Get("x-api-key"))
}

func (g *Gateway) comboOrder(name string, c interface {
	Order(*uint64) []string
}) []string {
	value, _ := g.comboPos.LoadOrStore(name, new(uint64))
	return c.Order(value.(*uint64))
}

func setCORS(w http.ResponseWriter, r *http.Request, origins string) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" || strings.HasPrefix(r.URL.Path, "/admin") {
		return
	}
	allowed := false
	for _, candidate := range strings.Split(origins, ",") {
		if strings.EqualFold(strings.TrimSpace(candidate), origin) {
			allowed = true
			break
		}
	}
	if !allowed {
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	requestedHeaders := strings.TrimSpace(r.Header.Get("Access-Control-Request-Headers"))
	if requestedHeaders == "" {
		requestedHeaders = "authorization, content-type, x-api-key"
	}
	w.Header().Set("Access-Control-Allow-Headers", requestedHeaders)
	w.Header().Set("Access-Control-Expose-Headers", "x-llmgate-request-id, x-llmgate-provider, x-llmgate-model, x-llmgate-strategy, x-llmgate-fallback, x-llmgate-fallback-from, x-llmgate-attempts")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.Header().Add("Vary", "Origin")
}

func (g *Gateway) authorizeClient(w http.ResponseWriter, r *http.Request) bool {
	if _, ok := g.authenticate(r); !ok {
		writeError(w, http.StatusUnauthorized, "invalid API key", types.FormatOpenAI)
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	data, err := json.Marshal(body)
	if err != nil {
		http.Error(w, "failed to encode response", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(data)
}

func writeError(w http.ResponseWriter, status int, message string, source types.Format) {
	w.Header().Set("Content-Type", "application/json")
	if status == http.StatusUnauthorized {
		w.Header().Set("WWW-Authenticate", "Bearer")
	}
	w.WriteHeader(status)
	w.Write(encodeErrorBody(status, message, source))
}
