package gateway

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"llmgate/internal/store"
)

func TestCacheAffinity(t *testing.T) {
	cases := []struct {
		name         string
		prompt       any
		header       string
		session      string
		user         string
		metadataUser string
		keyID        int64
		want         string
	}{
		{
			name:    "prompt cache key wins over session",
			prompt:  "conversation-1",
			header:  "x-session-id",
			session: "session-1",
			keyID:   7,
			want:    "cache:key:7:conversation-1",
		},
		{
			name:    "session fallback",
			header:  "x-session-id",
			session: "session-1",
			keyID:   7,
			want:    "session:key:7:session-1",
		},
		{
			name:    "open scope without a client key",
			header:  "x-llmgate-session-id",
			session: "session-1",
			want:    "session:open:session-1",
		},
		{
			name:   "empty without prompt or session",
			header: "x-session-id",
			keyID:  7,
			want:   "",
		},
		{
			name:    "blank prompt falls back to session",
			prompt:  "   ",
			header:  "x-session-id",
			session: "session-1",
			keyID:   7,
			want:    "session:key:7:session-1",
		},
		{
			name:    "non-string prompt falls back to session",
			prompt:  42,
			header:  "x-session-id",
			session: "session-1",
			keyID:   7,
			want:    "session:key:7:session-1",
		},
		{
			name:   "user fallback",
			header: "x-session-id",
			user:   "user-1",
			keyID:  7,
			want:   "user:key:7:user-1",
		},
		{
			name:         "metadata user fallback",
			header:       "x-session-id",
			metadataUser: "user-2",
			keyID:        7,
			want:         "user:key:7:user-2",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
			if tc.session != "" {
				req.Header.Set(tc.header, tc.session)
			}
			body := map[string]any{}
			if tc.prompt != nil {
				body["prompt_cache_key"] = tc.prompt
			}
			if tc.user != "" {
				body["user"] = tc.user
			}
			if tc.metadataUser != "" {
				body["metadata"] = map[string]any{"user_id": tc.metadataUser}
			}
			identity := &clientIdentity{open: true}
			if tc.keyID != 0 {
				identity = &clientIdentity{key: &store.ClientKey{ID: tc.keyID}}
			}
			if got := cacheAffinity(req, body, identity); got != tc.want {
				t.Errorf("cacheAffinity() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCacheAffinityScopesByClientKey(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	req.Header.Set("x-session-id", "shared-session")
	body := map[string]any{}

	first := cacheAffinity(req, body, &clientIdentity{key: &store.ClientKey{ID: 1}})
	second := cacheAffinity(req, body, &clientIdentity{key: &store.ClientKey{ID: 2}})
	if first == second {
		t.Fatalf("affinity did not change across client keys: %q", first)
	}
}

func TestSessionAffinityUsesSameProviderKey(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","created":1,"model":"gpt-4o","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)
	}))
	defer upstream.Close()
	useProviderURL(t, "openai", upstream.URL)

	g := testGateway(t, &Config{Providers: map[string][]string{"openai": {"sk-a", "sk-b"}}})
	body := `{"model":"openai/gpt-4o","messages":[{"role":"user","content":"hi"}]}`

	for i := 0; i < 2; i++ {
		rec := post(t, g, "/v1/chat/completions", body, map[string]string{"x-session-id": "session-1"})
		if rec.Code != http.StatusOK {
			t.Fatalf("session request %d status = %d body = %s", i, rec.Code, rec.Body.String())
		}
	}

	mu.Lock()
	sessionKeys := append([]string(nil), seen...)
	seen = nil
	mu.Unlock()
	if len(sessionKeys) != 2 {
		t.Fatalf("session upstream calls = %d, want 2", len(sessionKeys))
	}
	if sessionKeys[0] != sessionKeys[1] {
		t.Fatalf("session requests used different provider keys: %v", sessionKeys)
	}

	for i := 0; i < 2; i++ {
		rec := post(t, g, "/v1/chat/completions", body, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("sessionless request %d status = %d body = %s", i, rec.Code, rec.Body.String())
		}
	}

	mu.Lock()
	sessionlessKeys := append([]string(nil), seen...)
	mu.Unlock()
	if len(sessionlessKeys) != 2 {
		t.Fatalf("sessionless upstream calls = %d, want 2", len(sessionlessKeys))
	}
	if sessionlessKeys[0] == sessionlessKeys[1] {
		t.Errorf("sessionless requests did not rotate: %v", sessionlessKeys)
	}
}
