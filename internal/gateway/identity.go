package gateway

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/store"
)

type clientIdentity struct {
	key  *store.ClientKey
	open bool
}

func requestHost(r *http.Request) string {
	host := r.Host
	if trustProxy() {
		if forwarded := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); forwarded != "" {
			first, _, _ := strings.Cut(forwarded, ",")
			host = first
		}
	}
	return strings.TrimSpace(host)
}

func trustProxy() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("TRUST_PROXY")), "true")
}

func isLocalHost(host string) bool {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		return false
	}
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (g *Gateway) authenticate(r *http.Request) (*clientIdentity, bool) {
	local := isLocalHost(requestHost(r))
	if local && g.currentSettings().DisableAPIKeyAuth {
		return &clientIdentity{open: true}, true
	}

	provided := bearerToken(r)
	if g.store != nil {
		count, err := g.store.ClientKeyCount(r.Context())
		if err != nil {
			return nil, false
		}
		if count == 0 {
			if !local {
				return nil, false
			}
			return &clientIdentity{open: true}, true
		}
		if provided == "" {
			return nil, false
		}
		key, err := g.store.AuthenticateClientKey(r.Context(), provided)
		if err != nil || key == nil {
			return nil, false
		}
		return &clientIdentity{key: key}, true
	}

	if len(g.cfg.ClientKeys) == 0 {
		if !local {
			return nil, false
		}
		return &clientIdentity{open: true}, true
	}
	if provided == "" {
		return nil, false
	}
	for _, allowed := range g.cfg.ClientKeys {
		if subtle.ConstantTimeCompare([]byte(allowed), []byte(provided)) == 1 {
			return &clientIdentity{open: true}, true
		}
	}
	return nil, false
}

func keyLabel(key *store.ClientKey) string {
	if key.Name != "" {
		return key.Name
	}
	return key.Prefix
}

func filterBudgetedRoutes(routes []*provider.Route, identity *clientIdentity) []*provider.Route {
	if identity == nil || identity.key == nil || identity.key.MonthlyBudgetUSD == nil {
		return routes
	}
	allowed := make([]*provider.Route, 0, len(routes))
	for _, route := range routes {
		if route != nil && !route.Unlisted {
			allowed = append(allowed, route)
		}
	}
	return allowed
}

func filterAllowedRoutes(routes []*provider.Route, requested string, identity *clientIdentity) []*provider.Route {
	if identity == nil || identity.key == nil || len(identity.key.AllowedModels) == 0 {
		return routes
	}
	allowed := make([]*provider.Route, 0, len(routes))
	for _, route := range routes {
		if keyAllowsModel(identity.key.AllowedModels, requested, route) {
			allowed = append(allowed, route)
		}
	}
	return allowed
}

func keyAllowsModel(patterns []string, requested string, route *provider.Route) bool {
	for _, pattern := range patterns {
		if patternMatch(pattern, requested) {
			return true
		}
		if patternMatch(pattern, route.Provider.ID+"/"+route.Model.ID) {
			return true
		}
		if route.Provider.Alias != "" && patternMatch(pattern, route.Provider.Alias+"/"+route.Model.ID) {
			return true
		}
		if route.UpstreamID != "" && patternMatch(pattern, route.Provider.ID+"/"+route.UpstreamID) {
			return true
		}
	}
	return false
}

func patternMatch(pattern, value string) bool {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return false
	}
	if pattern == "*" {
		return true
	}
	if strings.HasSuffix(pattern, "/*") {
		return strings.HasPrefix(value, strings.TrimSuffix(pattern, "/*")+"/")
	}
	return pattern == value
}

func newRequestID() string {
	var data [16]byte
	if _, err := rand.Read(data[:]); err != nil {
		return "req_" + time.Now().Format("20060102150405.000000000")
	}
	return hex.EncodeToString(data[:])
}

func sessionID(r *http.Request) string {
	for _, header := range []string{"x-llmgate-session-id", "x-session-id", "x-litellm-session-id", "helicone-session-id"} {
		if value := strings.TrimSpace(r.Header.Get(header)); value != "" {
			return value
		}
	}
	return ""
}

func cacheAffinity(r *http.Request, body map[string]any, identity *clientIdentity) string {
	prefix := ""
	value := ""
	if prompt, ok := body["prompt_cache_key"].(string); ok {
		if prompt = strings.TrimSpace(prompt); prompt != "" {
			prefix = "cache:"
			value = prompt
		}
	}
	if value == "" {
		if session := sessionID(r); session != "" {
			prefix = "session:"
			value = session
		}
	}
	if value == "" {
		if user, ok := body["user"].(string); ok {
			if user = strings.TrimSpace(user); user != "" {
				prefix = "user:"
				value = user
			}
		}
	}
	if value == "" {
		if metadata, ok := body["metadata"].(map[string]any); ok {
			if user, ok := metadata["user_id"].(string); ok {
				if user = strings.TrimSpace(user); user != "" {
					prefix = "user:"
					value = user
				}
			}
		}
	}
	if value == "" {
		return ""
	}
	scope := "open"
	if identity != nil && identity.key != nil {
		scope = "key:" + strconv.FormatInt(identity.key.ID, 10)
	}
	return prefix + scope + ":" + value
}
