package gateway

import (
	"context"
	"os"
	"strconv"
	"strings"
	"time"

	"llmgate/internal/store"
)

const (
	settingRequestTimeout           = "gateway.request_timeout"
	settingTTFBTimeout              = "gateway.ttfb_timeout"
	settingStreamIdleTimeout        = "gateway.stream_idle_timeout"
	settingStreamHeartbeatInterval  = "gateway.stream_heartbeat_interval"
	settingMaxAttempts              = "gateway.max_attempts"
	settingCORSOrigins              = "gateway.cors_origins"
	settingAllowProviderServerTools = "gateway.allow_provider_server_tools"
	settingUsageRetentionDays       = "gateway.usage_retention_days"
	settingDisableAPIKeyAuth        = "gateway.disable_api_key_auth"
)

const (
	defaultRequestTimeout           = 2 * time.Hour
	defaultTTFBTimeout              = 10 * time.Minute
	defaultStreamIdleTimeout        = 0
	defaultStreamHeartbeatInterval  = 15 * time.Second
	defaultMaxAttempts              = 8
	defaultCORSOrigins              = ""
	defaultAllowProviderServerTools = false
	defaultUsageRetentionDays       = 90
	defaultDisableAPIKeyAuth        = false
)

type gatewaySettings struct {
	RequestTimeout           time.Duration
	TTFBTimeout              time.Duration
	StreamIdleTimeout        time.Duration
	StreamHeartbeatInterval  time.Duration
	MaxAttempts              int
	CORSOrigins              string
	AllowProviderServerTools bool
	UsageRetentionDays       int
	DisableAPIKeyAuth        bool
}

func defaultGatewaySettings() gatewaySettings {
	return gatewaySettings{
		RequestTimeout:           defaultRequestTimeout,
		TTFBTimeout:              defaultTTFBTimeout,
		StreamIdleTimeout:        defaultStreamIdleTimeout,
		StreamHeartbeatInterval:  defaultStreamHeartbeatInterval,
		MaxAttempts:              defaultMaxAttempts,
		CORSOrigins:              defaultCORSOrigins,
		AllowProviderServerTools: defaultAllowProviderServerTools,
		UsageRetentionDays:       defaultUsageRetentionDays,
		DisableAPIKeyAuth:        defaultDisableAPIKeyAuth,
	}
}

func (g *Gateway) currentSettings() gatewaySettings {
	g.settingsMu.Lock()
	defer g.settingsMu.Unlock()
	if !g.settingsLoaded.IsZero() && time.Since(g.settingsLoaded) < time.Second {
		return g.settingsCache
	}
	g.settingsCache = loadGatewaySettings(context.Background(), g.store)
	g.settingsLoaded = time.Now()
	return g.settingsCache
}

func (g *Gateway) invalidateSettings() {
	g.settingsMu.Lock()
	g.settingsLoaded = time.Time{}
	g.settingsMu.Unlock()
}

func loadGatewaySettings(ctx context.Context, st *store.Store) gatewaySettings {
	result := defaultGatewaySettings()
	values := map[string]string{}
	if st != nil {
		if stored, err := st.RuntimeSettings(ctx); err == nil {
			values = stored
		}
	}

	rawValue := func(key, env string) string {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			return value
		}
		return strings.TrimSpace(values[key])
	}
	duration := func(key, env string, fallback, min, max time.Duration, allowZero bool) time.Duration {
		raw := rawValue(key, env)
		if raw == "" {
			return fallback
		}
		parsed, err := time.ParseDuration(raw)
		if err != nil || parsed < 0 {
			return fallback
		}
		if parsed == 0 {
			if allowZero {
				return 0
			}
			return fallback
		}
		if parsed < min {
			return min
		}
		if parsed > max {
			return max
		}
		return parsed
	}

	result.RequestTimeout = duration(settingRequestTimeout, "GATEWAY_REQUEST_TIMEOUT", defaultRequestTimeout, time.Second, 24*time.Hour, false)
	result.TTFBTimeout = duration(settingTTFBTimeout, "GATEWAY_TTFB_TIMEOUT", defaultTTFBTimeout, time.Second, time.Hour, false)
	result.StreamIdleTimeout = duration(settingStreamIdleTimeout, "GATEWAY_STREAM_IDLE_TIMEOUT", defaultStreamIdleTimeout, 0, 30*time.Minute, true)
	result.StreamHeartbeatInterval = duration(settingStreamHeartbeatInterval, "GATEWAY_STREAM_HEARTBEAT_INTERVAL", defaultStreamHeartbeatInterval, 50*time.Millisecond, 10*time.Minute, true)

	rawAttempts := rawValue(settingMaxAttempts, "GATEWAY_MAX_ATTEMPTS")
	if rawAttempts != "" {
		if attempts, err := strconv.Atoi(rawAttempts); err == nil && attempts > 0 {
			if attempts > 32 {
				attempts = 32
			}
			result.MaxAttempts = attempts
		}
	}

	result.CORSOrigins = rawValue(settingCORSOrigins, "GATEWAY_CORS_ORIGINS")

	rawAllow := rawValue(settingAllowProviderServerTools, "ALLOW_PROVIDER_SERVER_TOOLS")
	if allow, err := strconv.ParseBool(rawAllow); err == nil {
		result.AllowProviderServerTools = allow
	}

	rawRetention := rawValue(settingUsageRetentionDays, "USAGE_RETENTION_DAYS")
	if days, err := strconv.Atoi(rawRetention); err == nil {
		result.UsageRetentionDays = clampUsageRetentionDays(days)
	}

	rawDisableAuth := rawValue(settingDisableAPIKeyAuth, "GATEWAY_DISABLE_API_KEY_AUTH")
	if disable, err := strconv.ParseBool(rawDisableAuth); err == nil {
		result.DisableAPIKeyAuth = disable
	}
	return result
}

func settingsValues(s gatewaySettings) map[string]any {
	return map[string]any{
		"requestTimeout":           s.RequestTimeout.String(),
		"ttfbTimeout":              s.TTFBTimeout.String(),
		"streamIdleTimeout":        s.StreamIdleTimeout.String(),
		"streamHeartbeatInterval":  s.StreamHeartbeatInterval.String(),
		"maxAttempts":              s.MaxAttempts,
		"corsOrigins":              s.CORSOrigins,
		"allowProviderServerTools": s.AllowProviderServerTools,
		"usageRetentionDays":       s.UsageRetentionDays,
		"disableApiKeyAuth":        s.DisableAPIKeyAuth,
	}
}

func defaultSettingsValues() map[string]any {
	return settingsValues(defaultGatewaySettings())
}

func settingsEnvOverrides() map[string]string {
	overrides := map[string]string{}
	for key, env := range map[string]string{
		"requestTimeout":           "GATEWAY_REQUEST_TIMEOUT",
		"ttfbTimeout":              "GATEWAY_TTFB_TIMEOUT",
		"streamIdleTimeout":        "GATEWAY_STREAM_IDLE_TIMEOUT",
		"streamHeartbeatInterval":  "GATEWAY_STREAM_HEARTBEAT_INTERVAL",
		"maxAttempts":              "GATEWAY_MAX_ATTEMPTS",
		"corsOrigins":              "GATEWAY_CORS_ORIGINS",
		"allowProviderServerTools": "ALLOW_PROVIDER_SERVER_TOOLS",
		"usageRetentionDays":       "USAGE_RETENTION_DAYS",
		"disableApiKeyAuth":        "GATEWAY_DISABLE_API_KEY_AUTH",
	} {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			overrides[key] = value
		}
	}
	return overrides
}

func clampUsageRetentionDays(days int) int {
	if days < 40 {
		return 40
	}
	if days > 3650 {
		return 3650
	}
	return days
}
