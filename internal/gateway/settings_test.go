package gateway

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestRuntimeSettings(t *testing.T) {
	g, _, secret := setupP0(t)

	rec := adminPost(t, g, secret, `{"action":"set-settings","requestTimeout":"45s","ttfbTimeout":"10s","streamIdleTimeout":"20s","streamHeartbeatInterval":"1s","maxAttempts":3,"corsOrigins":"https://app.example, https://other.example/","allowProviderServerTools":true,"usageRetentionDays":120,"disableApiKeyAuth":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("set settings status = %d body = %s", rec.Code, rec.Body.String())
	}
	settings := g.currentSettings()
	if settings.RequestTimeout != 45*time.Second || settings.TTFBTimeout != 10*time.Second ||
		settings.StreamIdleTimeout != 20*time.Second || settings.StreamHeartbeatInterval != time.Second ||
		settings.MaxAttempts != 3 {
		t.Errorf("settings = %+v", settings)
	}
	if settings.CORSOrigins != "https://app.example,https://other.example" {
		t.Errorf("cors origins = %q", settings.CORSOrigins)
	}
	if !settings.AllowProviderServerTools {
		t.Errorf("allow provider server tools = false, want true")
	}
	if settings.UsageRetentionDays != 120 {
		t.Errorf("usage retention days = %d, want 120", settings.UsageRetentionDays)
	}
	if !settings.DisableAPIKeyAuth {
		t.Errorf("disable api key auth = false, want true")
	}

	t.Setenv("GATEWAY_REQUEST_TIMEOUT", "15s")
	t.Setenv("GATEWAY_TTFB_TIMEOUT", "5s")
	t.Setenv("GATEWAY_STREAM_IDLE_TIMEOUT", "3s")
	t.Setenv("GATEWAY_STREAM_HEARTBEAT_INTERVAL", "2s")
	t.Setenv("GATEWAY_MAX_ATTEMPTS", "4")
	t.Setenv("GATEWAY_CORS_ORIGINS", "https://env.example")
	t.Setenv("ALLOW_PROVIDER_SERVER_TOOLS", "false")
	t.Setenv("USAGE_RETENTION_DAYS", "60")
	t.Setenv("GATEWAY_DISABLE_API_KEY_AUTH", "false")
	g.invalidateSettings()
	overridden := g.currentSettings()
	if overridden.RequestTimeout != 15*time.Second || overridden.TTFBTimeout != 5*time.Second ||
		overridden.StreamIdleTimeout != 3*time.Second || overridden.StreamHeartbeatInterval != 2*time.Second ||
		overridden.MaxAttempts != 4 {
		t.Errorf("env override settings = %+v", overridden)
	}
	if overridden.CORSOrigins != "https://env.example" {
		t.Errorf("env cors origins = %q, want https://env.example", overridden.CORSOrigins)
	}
	if overridden.AllowProviderServerTools {
		t.Errorf("env allow provider server tools = true, want false")
	}
	if overridden.UsageRetentionDays != 60 {
		t.Errorf("env usage retention days = %d, want 60", overridden.UsageRetentionDays)
	}
	if overridden.DisableAPIKeyAuth {
		t.Errorf("env disable api key auth = true, want false")
	}

	t.Setenv("GATEWAY_DISABLE_API_KEY_AUTH", "true")
	g.invalidateSettings()
	if !g.currentSettings().DisableAPIKeyAuth {
		t.Errorf("env disable api key auth = false, want true")
	}

	t.Setenv("USAGE_RETENTION_DAYS", "10")
	g.invalidateSettings()
	if got := g.currentSettings().UsageRetentionDays; got != 40 {
		t.Errorf("clamped usage retention days = %d, want 40", got)
	}

	clearSettingsEnv(t)
	rec = adminPost(t, g, secret, `{"action":"reset-settings"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("reset settings status = %d body = %s", rec.Code, rec.Body.String())
	}
	g.invalidateSettings()
	defaults := g.currentSettings()
	if defaults.RequestTimeout != defaultRequestTimeout ||
		defaults.TTFBTimeout != defaultTTFBTimeout ||
		defaults.StreamIdleTimeout != defaultStreamIdleTimeout ||
		defaults.StreamHeartbeatInterval != defaultStreamHeartbeatInterval ||
		defaults.MaxAttempts != defaultMaxAttempts {
		t.Errorf("defaults = %+v", defaults)
	}
	if defaults.CORSOrigins != defaultCORSOrigins {
		t.Errorf("default cors origins = %q", defaults.CORSOrigins)
	}
	if defaults.AllowProviderServerTools != defaultAllowProviderServerTools {
		t.Errorf("default allow provider server tools = %t", defaults.AllowProviderServerTools)
	}
	if defaults.UsageRetentionDays != defaultUsageRetentionDays {
		t.Errorf("default usage retention days = %d", defaults.UsageRetentionDays)
	}
	if defaults.DisableAPIKeyAuth != defaultDisableAPIKeyAuth {
		t.Errorf("default disable api key auth = %t", defaults.DisableAPIKeyAuth)
	}
}

func TestRuntimeSettingsValidation(t *testing.T) {
	g, _, secret := setupP0(t)

	for _, body := range []string{
		`{"action":"set-settings","corsOrigins":"app.example"}`,
		`{"action":"set-settings","corsOrigins":"https://"}`,
		`{"action":"set-settings","corsOrigins":"ftp://app.example"}`,
		`{"action":"set-settings","corsOrigins":"https://app.example/path"}`,
		`{"action":"set-settings","corsOrigins":"https://user:pass@app.example"}`,
		`{"action":"set-settings","usageRetentionDays":39}`,
		`{"action":"set-settings","usageRetentionDays":3651}`,
	} {
		rec := adminPost(t, g, secret, body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s status = %d body = %s", body, rec.Code, rec.Body.String())
		}
	}

	many := make([]string, maxCORSOrigins+1)
	for i := range many {
		many[i] = fmt.Sprintf("https://app%d.example", i)
	}
	overlong := "https://" + strings.Repeat("a", maxCORSOriginChars) + ".example"
	for _, origins := range []string{strings.Join(many, ","), overlong} {
		payload, err := json.Marshal(map[string]any{"action": "set-settings", "corsOrigins": origins})
		if err != nil {
			t.Fatal(err)
		}
		rec := adminPost(t, g, secret, string(payload))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("cors origins with %d bytes status = %d body = %s", len(origins), rec.Code, rec.Body.String())
		}
	}
}

func TestGetSettings(t *testing.T) {
	g, _, secret := setupP0(t)
	t.Setenv("GATEWAY_TTFB_TIMEOUT", "7s")
	g.invalidateSettings()

	rec := adminPost(t, g, secret, `{"action":"get-settings"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("get settings status = %d body = %s", rec.Code, rec.Body.String())
	}
	var response struct {
		Values   map[string]any    `json:"values"`
		Defaults map[string]any    `json:"defaults"`
		Env      map[string]string `json:"env"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{
		"requestTimeout",
		"ttfbTimeout",
		"streamIdleTimeout",
		"streamHeartbeatInterval",
		"maxAttempts",
		"corsOrigins",
		"allowProviderServerTools",
		"usageRetentionDays",
		"disableApiKeyAuth",
	} {
		if _, ok := response.Values[key]; !ok {
			t.Errorf("values missing %q", key)
		}
		if _, ok := response.Defaults[key]; !ok {
			t.Errorf("defaults missing %q", key)
		}
	}
	if got := response.Values["ttfbTimeout"]; got != "7s" {
		t.Errorf("values ttfbTimeout = %v, want 7s", got)
	}
	if got := response.Env["ttfbTimeout"]; got != "7s" {
		t.Errorf("env ttfbTimeout = %q, want 7s", got)
	}
	if got := response.Values["corsOrigins"]; got != defaultCORSOrigins {
		t.Errorf("values corsOrigins = %v, want %q", got, defaultCORSOrigins)
	}
	if got := response.Values["usageRetentionDays"]; got != float64(defaultUsageRetentionDays) {
		t.Errorf("values usageRetentionDays = %v, want %d", got, defaultUsageRetentionDays)
	}
	if got := response.Values["disableApiKeyAuth"]; got != defaultDisableAPIKeyAuth {
		t.Errorf("values disableApiKeyAuth = %v, want %t", got, defaultDisableAPIKeyAuth)
	}
}

func clearSettingsEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"GATEWAY_REQUEST_TIMEOUT",
		"GATEWAY_TTFB_TIMEOUT",
		"GATEWAY_STREAM_IDLE_TIMEOUT",
		"GATEWAY_STREAM_HEARTBEAT_INTERVAL",
		"GATEWAY_MAX_ATTEMPTS",
		"GATEWAY_CORS_ORIGINS",
		"ALLOW_PROVIDER_SERVER_TOOLS",
		"USAGE_RETENTION_DAYS",
		"GATEWAY_DISABLE_API_KEY_AUTH",
	} {
		t.Setenv(key, "")
	}
}
