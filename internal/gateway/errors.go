package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"llmgate/internal/types"
)

func errNoProviderKeys(providerID string) error {
	return errors.New(`no credentials configured for provider "` + providerID + `"`)
}

type errorInfo struct {
	Type string
	Code string
}

var statusErrors = map[int]errorInfo{
	400: {Type: "invalid_request_error", Code: "bad_request"},
	401: {Type: "authentication_error", Code: "invalid_api_key"},
	402: {Type: "billing_error", Code: "payment_required"},
	403: {Type: "permission_error", Code: "insufficient_quota"},
	404: {Type: "invalid_request_error", Code: "model_not_found"},
	406: {Type: "invalid_request_error", Code: "model_not_supported"},
	429: {Type: "rate_limit_error", Code: "rate_limit_exceeded"},
	500: {Type: "server_error", Code: "internal_server_error"},
	502: {Type: "server_error", Code: "bad_gateway"},
	503: {Type: "server_error", Code: "service_unavailable"},
	504: {Type: "server_error", Code: "gateway_timeout"},
}

var defaultMessages = map[int]string{
	400: "Bad request",
	401: "Invalid API key provided",
	402: "Payment required",
	403: "You exceeded your current quota",
	404: "Model not found",
	406: "Model not supported",
	429: "Rate limit exceeded",
	500: "Internal server error",
	502: "Bad gateway - upstream provider error",
	503: "Service temporarily unavailable",
	504: "Gateway timeout",
}

func errorFor(status int) errorInfo {
	if info, ok := statusErrors[status]; ok {
		return info
	}
	if status >= 500 {
		return errorInfo{Type: "server_error", Code: "internal_server_error"}
	}
	return errorInfo{Type: "invalid_request_error", Code: "bad_request"}
}

func errorMessage(status int, message string) string {
	if message != "" {
		return message
	}
	if msg, ok := defaultMessages[status]; ok {
		return msg
	}
	return "An error occurred"
}

func openAIError(status int, message string) map[string]any {
	info := errorFor(status)
	return map[string]any{
		"error": map[string]any{
			"message": errorMessage(status, message),
			"type":    info.Type,
			"code":    info.Code,
		},
	}
}

func claudeError(status int, message string) map[string]any {
	info := errorFor(status)
	return map[string]any{
		"type": "error",
		"error": map[string]any{
			"type":    info.Type,
			"message": errorMessage(status, message),
		},
	}
}

func encodeErrorBody(status int, message string, source types.Format) []byte {
	var body any = openAIError(status, message)
	if source == types.FormatClaude {
		body = claudeError(status, message)
	}
	data, _ := json.Marshal(body)
	return data
}

type errorClass string

const (
	errorClassClient    errorClass = "client_fault"
	errorClassContext   errorClass = "context_window"
	errorClassContent   errorClass = "content_policy"
	errorClassAuth      errorClass = "auth"
	errorClassQuota     errorClass = "quota"
	errorClassModel     errorClass = "model_access"
	errorClassRate      errorClass = "rate_limit"
	errorClassTransient errorClass = "transient"
	errorClassTimeout   errorClass = "timeout"
	errorClassCancelled errorClass = "cancelled"
)

type fallbackDecision struct {
	Class         errorClass
	Fallback      bool
	RequestScoped bool
	Cooldown      time.Duration
	RouteCooldown time.Duration
	Backoff       bool
	RetryAfter    time.Duration
	RetrySameKey  bool
}

const (
	cooldownAuth         = 10 * time.Minute
	cooldownModel        = 5 * time.Minute
	cooldownRate         = 30 * time.Second
	cooldownKeyTransient = 5 * time.Second
	cooldownRoute        = 30 * time.Second
	maxRetryAfter        = 60 * time.Second
)

var (
	contextMarkers = []string{
		"context length", "context window", "maximum context", "prompt is too long",
		"input is too long", "too many tokens", "token limit", "context_length",
	}
	contentMarkers = []string{
		"content policy", "content filter", "content_filter", "safety system",
		"responsible ai", "moderation", "policy violation", "blocked by",
	}
	authMarkers = []string{
		"invalid api key", "incorrect api key", "authentication", "unauthorized",
		"no credentials", "request not allowed", "permission denied",
	}
	quotaMarkers = []string{
		"quota exceeded", "insufficient quota", "insufficient credit",
		"credit balance is too low", "billing", "payment required",
	}
	modelMarkers = []string{
		"model not found", "model_not_found", "model does not exist", "deploymentnotfound",
		"deployment not found", "model is not available", "unsupported model",
	}
	rateMarkers = []string{"rate limit", "too many requests", "requests per minute", "tokens per minute"}
)

func containsMarker(message string, markers []string) bool {
	for _, marker := range markers {
		if strings.Contains(message, marker) {
			return true
		}
	}
	return false
}

func classifyUpstream(status int, message string) fallbackDecision {
	lower := strings.ToLower(message)

	if status < 500 {
		if containsMarker(lower, contextMarkers) {
			return fallbackDecision{Class: errorClassContext, Fallback: true}
		}
		if containsMarker(lower, contentMarkers) {
			return fallbackDecision{Class: errorClassContent, Fallback: true}
		}
	}
	if status < 400 {
		if containsMarker(lower, authMarkers) {
			return fallbackDecision{Class: errorClassAuth, Fallback: true, Cooldown: cooldownAuth}
		}
		if containsMarker(lower, quotaMarkers) {
			return fallbackDecision{Class: errorClassQuota, Fallback: true, Cooldown: cooldownAuth}
		}
		if containsMarker(lower, modelMarkers) {
			return fallbackDecision{Class: errorClassModel, Fallback: true, RouteCooldown: cooldownModel}
		}
		if containsMarker(lower, rateMarkers) {
			return fallbackDecision{
				Class:        errorClassRate,
				Fallback:     true,
				Cooldown:     cooldownRate,
				Backoff:      true,
				RetrySameKey: true,
			}
		}
		if strings.Contains(lower, "overloaded") || strings.Contains(lower, "capacity") {
			return fallbackDecision{
				Class:         errorClassTransient,
				Fallback:      true,
				Cooldown:      cooldownKeyTransient,
				RouteCooldown: cooldownRoute,
				Backoff:       true,
				RetrySameKey:  true,
			}
		}
		if strings.Contains(lower, "improperly formed request") {
			return fallbackDecision{Class: errorClassClient, RequestScoped: true}
		}
	}

	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fallbackDecision{Class: errorClassAuth, Fallback: true, Cooldown: cooldownAuth}
	case http.StatusPaymentRequired:
		return fallbackDecision{Class: errorClassQuota, Fallback: true, Cooldown: cooldownAuth}
	case http.StatusNotFound, http.StatusNotAcceptable:
		return fallbackDecision{Class: errorClassModel, Fallback: true, RouteCooldown: cooldownModel}
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return fallbackDecision{
			Class:         errorClassTimeout,
			Fallback:      true,
			Cooldown:      cooldownKeyTransient,
			RouteCooldown: cooldownRoute,
			RetrySameKey:  true,
		}
	case http.StatusTooManyRequests:
		return fallbackDecision{
			Class:        errorClassRate,
			Fallback:     true,
			Cooldown:     cooldownRate,
			Backoff:      true,
			RetrySameKey: true,
		}
	case http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable:
		return fallbackDecision{
			Class:         errorClassTransient,
			Fallback:      true,
			Cooldown:      cooldownKeyTransient,
			RouteCooldown: cooldownRoute,
			RetrySameKey:  true,
		}
	}
	if status == 529 {
		return fallbackDecision{
			Class:         errorClassTransient,
			Fallback:      true,
			Cooldown:      cooldownKeyTransient,
			RouteCooldown: cooldownRoute,
			Backoff:       true,
			RetrySameKey:  true,
		}
	}
	if status >= 400 && status < 500 {
		return fallbackDecision{Class: errorClassClient, RequestScoped: true}
	}
	return fallbackDecision{
		Class:         errorClassTransient,
		Fallback:      true,
		Cooldown:      cooldownKeyTransient,
		RouteCooldown: cooldownRoute,
		RetrySameKey:  true,
	}
}

func classifyUpstreamResponse(status int, message string, header http.Header, now time.Time) fallbackDecision {
	decision := classifyUpstream(status, message)
	if strings.EqualFold(strings.TrimSpace(header.Get("x-should-retry")), "false") {
		decision.Fallback = false
		decision.RetrySameKey = false
		decision.RequestScoped = true
	}
	switch decision.Class {
	case errorClassRate, errorClassTransient, errorClassTimeout:
		if hint := retryAfterDuration(header, now); hint > 0 {
			decision.RetryAfter = hint
			decision.Cooldown = hint
			decision.Backoff = false
		}
	}
	return decision
}

func retryAfterDuration(header http.Header, now time.Time) time.Duration {
	value := strings.TrimSpace(header.Get("Retry-After"))
	if value == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(value); err == nil && seconds >= 0 {
		return clampDuration(time.Duration(seconds)*time.Second, time.Second, maxRetryAfter)
	}
	if date, err := http.ParseTime(value); err == nil {
		return clampDuration(date.Sub(now), time.Second, maxRetryAfter)
	}
	return 0
}

func clampDuration(value, low, high time.Duration) time.Duration {
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}

func upstreamErrorMessage(body []byte, status int) string {
	text := strings.TrimSpace(string(body))
	if text == "" {
		return defaultMessages[status]
	}
	var parsed map[string]any
	if err := json.Unmarshal(body, &parsed); err == nil {
		if errObj, ok := parsed["error"].(map[string]any); ok {
			if msg, ok := errObj["message"].(string); ok && msg != "" {
				return msg
			}
		}
		if msg, ok := parsed["message"].(string); ok && msg != "" {
			return msg
		}
		if errText, ok := parsed["error"].(string); ok && errText != "" {
			return errText
		}
	}
	if len(text) > 2000 {
		text = text[:2000]
	}
	return text
}
