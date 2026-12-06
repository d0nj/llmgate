package gateway

import (
	"net/http"
	"testing"
	"time"
)

func TestClassifyUpstream(t *testing.T) {
	cases := []struct {
		name    string
		status  int
		message string
		check   func(t *testing.T, got fallbackDecision)
	}{
		{
			name: "rate limit text with 400 is client scoped", status: 400, message: "Rate limit exceeded for requests",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassClient || !got.RequestScoped {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "rate limit text with 200", status: 200, message: "Rate limit exceeded for requests",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassRate || !got.Fallback || !got.RetrySameKey {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "quota text with 500 is transient", status: 500, message: "quota exceeded for this key",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassTransient {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "content text with 500 is transient", status: 500, message: "blocked by content policy",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassTransient || !got.Fallback {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "quota text with 200", status: 200, message: "quota exceeded for this key",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassQuota || got.Cooldown != cooldownAuth {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "reflected auth marker in 404 is model scoped", status: 404, message: "model \"invalid api key\" not found",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassModel || got.Cooldown != 0 || got.RouteCooldown != cooldownModel {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "overloaded text", status: 529, message: "model is overloaded",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassTransient || !got.RetrySameKey {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "no credentials text", status: 200, message: "no credentials available",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassAuth || got.Cooldown != cooldownAuth {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "request not allowed text", status: 403, message: "request not allowed",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassAuth {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "401", status: 401, message: "invalid api key",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassAuth || got.Cooldown != cooldownAuth {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "404 is model scoped", status: 404, message: "not found",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassModel || got.Cooldown != 0 || got.RouteCooldown != cooldownModel {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "429", status: 429, message: "",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassRate || !got.RetrySameKey {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "context window", status: 400, message: "context length exceeded",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassContext || !got.Fallback || got.RequestScoped {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "content policy", status: 400, message: "blocked by content policy",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassContent || !got.Fallback || got.RequestScoped {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "request scoped 422", status: 422, message: "invalid tool schema",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassClient || !got.RequestScoped {
					t.Errorf("got %+v", got)
				}
			},
		},
		{
			name: "unknown 5xx", status: 500, message: "boom",
			check: func(t *testing.T, got fallbackDecision) {
				if got.Class != errorClassTransient || got.RouteCooldown != cooldownRoute {
					t.Errorf("got %+v", got)
				}
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tc.check(t, classifyUpstream(tc.status, tc.message))
		})
	}
}

func TestRetryAfter(t *testing.T) {
	now := time.Now()
	header := http.Header{}
	header.Set("Retry-After", "2")
	decision := classifyUpstreamResponse(http.StatusTooManyRequests, "", header, now)
	if decision.RetryAfter != 2*time.Second || decision.Cooldown != 2*time.Second || decision.Backoff {
		t.Errorf("seconds decision = %+v", decision)
	}

	header.Set("Retry-After", now.Add(3*time.Second).UTC().Format(http.TimeFormat))
	decision = classifyUpstreamResponse(http.StatusTooManyRequests, "", header, now)
	if decision.RetryAfter < 2*time.Second || decision.RetryAfter > 4*time.Second {
		t.Errorf("date decision = %+v", decision)
	}

	header.Set("Retry-After", "3600")
	decision = classifyUpstreamResponse(http.StatusTooManyRequests, "", header, now)
	if decision.RetryAfter != maxRetryAfter {
		t.Errorf("clamped decision = %+v", decision)
	}
}

func TestUpstreamErrorMessage(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{"openai shape", `{"error":{"message":"bad thing"}}`, "bad thing"},
		{"message field", `{"message":"nope"}`, "nope"},
		{"error string", `{"error":"plain"}`, "plain"},
		{"raw text", "gateway exploded", "gateway exploded"},
		{"empty", "", "Rate limit exceeded"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := upstreamErrorMessage([]byte(tc.body), 429)
			if got != tc.want {
				t.Errorf("upstreamErrorMessage = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOpenAIErrorBody(t *testing.T) {
	body := openAIError(429, "")
	err, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatal("missing error object")
	}
	if err["type"] != "rate_limit_error" || err["code"] != "rate_limit_exceeded" {
		t.Errorf("unexpected error fields: %v", err)
	}
	if err["message"] != "Rate limit exceeded" {
		t.Errorf("unexpected message: %v", err["message"])
	}
}

func TestClaudeErrorBody(t *testing.T) {
	body := claudeError(401, "bad key")
	if body["type"] != "error" {
		t.Fatalf("missing type=error: %v", body)
	}
	err, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatal("missing error object")
	}
	if err["type"] != "authentication_error" {
		t.Errorf("unexpected error type: %v", err["type"])
	}
}
