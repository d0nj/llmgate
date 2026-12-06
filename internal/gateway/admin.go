package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"llmgate/internal/catalog"
	"llmgate/internal/combo"
	"llmgate/internal/executor"
	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/types"
)

const (
	defaultUsageLimit  = 100
	maxUsageLimit      = 1000
	maxCORSOrigins     = 100
	maxCORSOriginChars = 255
)

var (
	providerSlug      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)
	providerFormatSet = map[types.Format]bool{
		types.FormatOpenAI:          true,
		types.FormatClaude:          true,
		types.FormatGemini:          true,
		types.FormatOpenAIResponses: true,
	}
	comboStrategySet = map[string]bool{
		"ordered":     true,
		"round-robin": true,
		"cheapest":    true,
		"quality":     true,
		"fastest":     true,
		"custom":      true,
		"fallback":    true,
	}
)

type commandError struct {
	Status  int
	Message string
}

func (e *commandError) Error() string {
	return e.Message
}

type adminResult struct {
	Status int
	Body   any
}

type providerCommand struct {
	Provider provider.Provider `json:"provider"`
}

type connectProviderCommand struct {
	Provider provider.Provider `json:"provider"`
	Key      string            `json:"key"`
}

type idCommand struct {
	ID string `json:"id"`
}

type syncModelsCommand struct {
	Provider string `json:"provider"`
}

type providerKeyCommand struct {
	Provider string `json:"provider"`
	Key      string `json:"key"`
}

type providerKeyIDCommand struct {
	ID int64 `json:"id"`
}

type baseURLCommand struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl"`
}

type clientKeyCommand struct {
	Name             string       `json:"name"`
	Key              string       `json:"key"`
	AllowedModels    []string     `json:"allowedModels"`
	MonthlyBudgetUSD *float64     `json:"monthlyBudgetUsd"`
	RPMLimit         *int         `json:"rpmLimit"`
	TPMLimit         *int         `json:"tpmLimit"`
	ExpiresAt        optionalTime `json:"expiresAt"`
}

type updateClientKeyCommand struct {
	ID               int64        `json:"id"`
	Name             *string      `json:"name"`
	AllowedModels    *[]string    `json:"allowedModels"`
	MonthlyBudgetUSD *float64     `json:"monthlyBudgetUsd"`
	RPMLimit         *int         `json:"rpmLimit"`
	TPMLimit         *int         `json:"tpmLimit"`
	ExpiresAt        optionalTime `json:"expiresAt"`
	ClearBudget      bool         `json:"clearBudget"`
	ClearRPM         bool         `json:"clearRpm"`
	ClearTPM         bool         `json:"clearTpm"`
	ClearExpiry      bool         `json:"clearExpiry"`
	Revoked          *bool        `json:"revoked"`
}

type aliasCommand struct {
	Alias  string `json:"alias"`
	Target string `json:"target"`
}

type deleteAliasCommand struct {
	Alias string `json:"alias"`
}

type comboCommand struct {
	Name     string       `json:"name"`
	Strategy string       `json:"strategy"`
	Models   []string     `json:"models"`
	Config   combo.Config `json:"config"`
}

type deleteComboCommand struct {
	Name string `json:"name"`
}

type runtimeSettingsCommand struct {
	RequestTimeout           *string `json:"requestTimeout"`
	TTFBTimeout              *string `json:"ttfbTimeout"`
	StreamIdleTimeout        *string `json:"streamIdleTimeout"`
	StreamHeartbeatInterval  *string `json:"streamHeartbeatInterval"`
	MaxAttempts              *int    `json:"maxAttempts"`
	CORSOrigins              *string `json:"corsOrigins"`
	AllowProviderServerTools *bool   `json:"allowProviderServerTools"`
	UsageRetentionDays       *int    `json:"usageRetentionDays"`
	DisableAPIKeyAuth        *bool   `json:"disableApiKeyAuth"`
}

type setModelCommand struct {
	Provider string         `json:"provider"`
	Model    provider.Model `json:"model"`
}

type updateModelCommand struct {
	Provider          string    `json:"provider"`
	Model             string    `json:"model"`
	Name              *string   `json:"name"`
	UpstreamID        *string   `json:"upstreamId"`
	Kind              *string   `json:"kind"`
	TargetFormat      *string   `json:"targetFormat"`
	Capabilities      *[]string `json:"capabilities"`
	InputPrice        *float64  `json:"inputPrice"`
	OutputPrice       *float64  `json:"outputPrice"`
	CachedInputPrice  *float64  `json:"cachedInputPrice"`
	IntelligenceIndex *float64  `json:"intelligenceIndex"`
	Speed             *float64  `json:"speed"`
	ContextWindow     *int      `json:"contextWindow"`
	MaxOutputTokens   *int      `json:"maxOutputTokens"`
	ManualOverride    *bool     `json:"manualOverride"`
}

type usageCommand struct {
	Since       optionalTime `json:"since"`
	ClientKeyID int64        `json:"clientKeyId"`
	Limit       int          `json:"limit"`
}

type optionalTime struct {
	value *time.Time
}

func (o *optionalTime) UnmarshalJSON(data []byte) error {
	var raw any
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	o.value = timePtrField(raw)
	return nil
}

func (g *Gateway) handleAdmin(w http.ResponseWriter, r *http.Request) {
	if g.store == nil {
		writeError(w, http.StatusNotFound, "admin API requires the database", types.FormatOpenAI)
		return
	}
	if !g.adminAuthorized(r) {
		writeError(w, http.StatusUnauthorized, "invalid admin password", types.FormatOpenAI)
		return
	}
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method not allowed", types.FormatOpenAI)
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "content type must be application/json", types.FormatOpenAI)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || !adminOriginAllowed(parsed.Host, r) {
			writeError(w, http.StatusForbidden, "cross-origin admin request", types.FormatOpenAI)
			return
		}
	}
	if site := strings.ToLower(r.Header.Get("Sec-Fetch-Site")); site == "cross-site" || site == "same-site" {
		writeError(w, http.StatusForbidden, "cross-site admin request", types.FormatOpenAI)
		return
	}
	g.adminAction(w, r)
}

func adminOriginAllowed(originHost string, r *http.Request) bool {
	if strings.EqualFold(originHost, r.Host) {
		return true
	}
	if os.Getenv("TRUST_PROXY") != "true" {
		return false
	}
	for _, value := range strings.Split(r.Header.Get("x-forwarded-host"), ",") {
		if host := strings.TrimSpace(value); host != "" && strings.EqualFold(originHost, host) {
			return true
		}
	}
	return false
}

func (g *Gateway) adminAuthorized(r *http.Request) bool {
	cookie, err := r.Cookie("llmgate_session")
	if err != nil || cookie.Value == "" {
		return false
	}
	secret, err := g.store.SessionSecret(r.Context())
	if err != nil || secret == "" {
		return false
	}
	return validSessionToken(cookie.Value, secret, time.Now())
}

func (g *Gateway) adminAction(w http.ResponseWriter, r *http.Request) {
	raw, err := readAdminBody(w, r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error(), types.FormatOpenAI)
		return
	}

	var command struct {
		Action string `json:"action"`
	}
	if err := json.Unmarshal(raw, &command); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error(), types.FormatOpenAI)
		return
	}

	result, commandErr := g.dispatchAdmin(r.Context(), command.Action, raw)
	if commandErr != nil {
		writeError(w, commandErr.Status, commandErr.Message, types.FormatOpenAI)
		return
	}
	writeJSON(w, result.Status, result.Body)
}

func readAdminBody(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	defer r.Body.Close()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return nil, errors.New("invalid JSON body: " + err.Error())
	}
	offset, complete, err := scanJSON(data)
	if err != nil {
		return nil, err
	}
	if complete && len(bytes.TrimSpace(data[offset:])) > 0 {
		return nil, errors.New("invalid JSON body: trailing data after top-level value")
	}
	return data, nil
}

func (g *Gateway) dispatchAdmin(ctx context.Context, action string, raw []byte) (adminResult, *commandError) {
	switch action {
	case "set-provider":
		return g.commandSetProvider(ctx, raw)
	case "connect-provider":
		return g.commandConnectProvider(ctx, raw)
	case "delete-provider":
		return g.commandDeleteProvider(ctx, raw)
	case "sync-models":
		return g.commandSyncModels(ctx, raw)
	case "add-provider-key":
		return g.commandAddProviderKey(ctx, raw)
	case "delete-provider-key":
		return g.commandDeleteProviderKey(ctx, raw)
	case "set-provider-base-url":
		return g.commandSetProviderBaseURL(ctx, raw)
	case "add-client-key":
		return g.commandAddClientKey(ctx, raw)
	case "update-client-key":
		return g.commandUpdateClientKey(ctx, raw)
	case "delete-client-key":
		return g.commandDeleteClientKey(ctx, raw)
	case "set-alias":
		return g.commandSetAlias(ctx, raw)
	case "delete-alias":
		return g.commandDeleteAlias(ctx, raw)
	case "set-combo":
		return g.commandSetCombo(ctx, raw)
	case "delete-combo":
		return g.commandDeleteCombo(ctx, raw)
	case "set-model":
		return g.commandSetModel(ctx, raw)
	case "update-model":
		return g.commandUpdateModel(ctx, raw)
	case "get-settings":
		return g.commandGetSettings(ctx), nil
	case "set-settings":
		return g.commandSetSettings(ctx, raw)
	case "reset-settings":
		return g.commandResetSettings(ctx, raw)
	case "usage":
		return g.commandUsage(ctx, raw)
	default:
		return adminResult{}, badRequest("unknown action \"" + action + "\"")
	}
}

func (g *Gateway) commandSetProvider(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[providerCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	definition := payload.Provider
	if err := normalizeProvider(&definition); err != nil {
		return adminResult{}, err
	}
	if err := g.store.SaveProvider(ctx, definition); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandConnectProvider(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[connectProviderCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	definition := payload.Provider
	definition.ID = strings.TrimSpace(definition.ID)
	definition.Alias = strings.TrimSpace(definition.Alias)
	if definition.ID != "" && definition.Alias == "" {
		definition.Alias = definition.ID
	}
	if err := normalizeProvider(&definition); err != nil {
		return adminResult{}, err
	}
	key := strings.TrimSpace(payload.Key)
	if key == "" {
		return adminResult{}, badRequest("key is required")
	}
	if _, err := g.store.ConnectProvider(ctx, definition, key); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandDeleteProvider(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[idCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	providerID := strings.TrimSpace(payload.ID)
	if providerID == "" {
		return adminResult{}, badRequest("id is required")
	}
	if err := g.store.DeleteProvider(ctx, providerID); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandSyncModels(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[syncModelsCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	providerID := strings.TrimSpace(payload.Provider)
	result, err := g.catalog.Sync(ctx, providerID)
	if err != nil {
		return adminResult{}, syncModelsError(err)
	}
	body := map[string]any{
		"ok":      true,
		"count":   result.Fetched,
		"total":   result.Total,
		"removed": result.Removed,
		"priced":  result.Priced,
		"scored":  result.Scored,
	}
	if result.PricingError != "" {
		body["pricingError"] = result.PricingError
	}
	if result.BenchmarkError != "" {
		body["benchmarkError"] = result.BenchmarkError
	}
	return adminResult{Status: http.StatusOK, Body: body}, nil
}

func syncModelsError(err error) *commandError {
	switch {
	case errors.Is(err, catalog.ErrProviderNotFound):
		return notFound(err.Error())
	case errors.Is(err, catalog.ErrProviderKey):
		return badRequest(err.Error())
	case errors.Is(err, catalog.ErrFetch):
		return &commandError{Status: http.StatusBadGateway, Message: err.Error()}
	default:
		return internalError(err)
	}
}

func (g *Gateway) commandAddProviderKey(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[providerKeyCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	providerID := strings.TrimSpace(payload.Provider)
	if !g.providerDefined(ctx, providerID) {
		return adminResult{}, badRequest("unknown provider \"" + providerID + "\"")
	}
	key := strings.TrimSpace(payload.Key)
	if key == "" {
		return adminResult{}, badRequest("key is required")
	}
	stored, err := g.store.AddProviderKey(ctx, providerID, key)
	if err != nil {
		return adminResult{}, internalError(err)
	}
	return adminResult{Status: http.StatusCreated, Body: map[string]any{"id": stored.ID}}, nil
}

func (g *Gateway) commandDeleteProviderKey(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[providerKeyIDCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	if payload.ID <= 0 {
		return adminResult{}, badRequest("id is required")
	}
	if err := g.store.DeleteProviderKey(ctx, payload.ID); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandSetProviderBaseURL(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[baseURLCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	providerID := strings.TrimSpace(payload.Provider)
	definition, err := g.store.ProviderDefinition(ctx, providerID)
	if err != nil {
		return adminResult{}, internalError(err)
	}
	if definition == nil {
		return adminResult{}, badRequest("unknown provider \"" + providerID + "\"")
	}
	baseURL := strings.TrimSpace(payload.BaseURL)
	if err := validateBaseURL(baseURL); err != nil {
		return adminResult{}, badRequest(err.Error())
	}
	definition.BaseURL = baseURL
	if err := g.store.SaveProvider(ctx, *definition); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandAddClientKey(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[clientKeyCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		return adminResult{}, badRequest("name is required")
	}
	if err := validateNonNegative("monthlyBudgetUsd", payload.MonthlyBudgetUSD); err != nil {
		return adminResult{}, err
	}
	if err := validateNonNegativeInt("rpmLimit", payload.RPMLimit); err != nil {
		return adminResult{}, err
	}
	if err := validateNonNegativeInt("tpmLimit", payload.TPMLimit); err != nil {
		return adminResult{}, err
	}
	input := store.ClientKeyInput{
		Name:             name,
		Key:              strings.TrimSpace(payload.Key),
		AllowedModels:    trimmedStrings(payload.AllowedModels),
		MonthlyBudgetUSD: payload.MonthlyBudgetUSD,
		RPMLimit:         payload.RPMLimit,
		TPMLimit:         payload.TPMLimit,
		ExpiresAt:        payload.ExpiresAt.value,
	}
	created, plaintext, err := g.store.AddClientKey(ctx, input)
	if err != nil {
		return adminResult{}, internalError(err)
	}
	return adminResult{
		Status: http.StatusCreated,
		Body:   map[string]any{"id": created.ID, "key": plaintext, "prefix": created.Prefix},
	}, nil
}

func (g *Gateway) commandUpdateClientKey(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[updateClientKeyCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	if payload.ID <= 0 {
		return adminResult{}, badRequest("id is required")
	}
	if err := validateNonNegative("monthlyBudgetUsd", payload.MonthlyBudgetUSD); err != nil {
		return adminResult{}, err
	}
	if err := validateNonNegativeInt("rpmLimit", payload.RPMLimit); err != nil {
		return adminResult{}, err
	}
	if err := validateNonNegativeInt("tpmLimit", payload.TPMLimit); err != nil {
		return adminResult{}, err
	}
	patch := store.ClientKeyPatch{
		MonthlyBudgetUSD: payload.MonthlyBudgetUSD,
		RPMLimit:         payload.RPMLimit,
		TPMLimit:         payload.TPMLimit,
		ExpiresAt:        payload.ExpiresAt.value,
		ClearBudget:      payload.ClearBudget,
		ClearRPM:         payload.ClearRPM,
		ClearTPM:         payload.ClearTPM,
		ClearExpiry:      payload.ClearExpiry,
		Revoked:          payload.Revoked,
	}
	if payload.Name != nil {
		name := strings.TrimSpace(*payload.Name)
		patch.Name = &name
	}
	if payload.AllowedModels != nil {
		models := trimmedStrings(*payload.AllowedModels)
		patch.AllowedModels = &models
	}
	if err := g.store.UpdateClientKey(ctx, payload.ID, patch); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandDeleteClientKey(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[providerKeyIDCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	if payload.ID <= 0 {
		return adminResult{}, badRequest("id is required")
	}
	if err := g.store.DeleteClientKey(ctx, payload.ID); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandSetAlias(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[aliasCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	alias := strings.TrimSpace(payload.Alias)
	target := strings.TrimSpace(payload.Target)
	if alias == "" || target == "" {
		return adminResult{}, badRequest("alias and target are required")
	}
	if err := g.store.SetAlias(ctx, alias, target); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandDeleteAlias(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[deleteAliasCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	alias := strings.TrimSpace(payload.Alias)
	if alias == "" {
		return adminResult{}, badRequest("alias is required")
	}
	if err := g.store.DeleteAlias(ctx, alias); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandSetCombo(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[comboCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	name := strings.TrimSpace(payload.Name)
	models := trimmedStrings(payload.Models)
	if name == "" || len(models) == 0 {
		return adminResult{}, badRequest("name and models are required")
	}
	strategy := strings.ToLower(strings.TrimSpace(payload.Strategy))
	if strategy == "" {
		strategy = "fallback"
	}
	if !comboStrategySet[strategy] {
		return adminResult{}, badRequest("invalid combo strategy \"" + strategy + "\"")
	}
	if payload.Config.MinQuality < 0 {
		return adminResult{}, badRequest("minQuality must be non-negative")
	}
	if payload.Config.MaxBlendedPrice < 0 {
		return adminResult{}, badRequest("maxBlendedPrice must be non-negative")
	}
	if payload.Config.MinContextWindow < 0 {
		return adminResult{}, badRequest("minContextWindow must be non-negative")
	}
	if err := g.store.SetCombo(ctx, name, strategy, models, payload.Config); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandGetSettings(ctx context.Context) adminResult {
	return adminResult{
		Status: http.StatusOK,
		Body: map[string]any{
			"values":   settingsValues(g.currentSettings()),
			"defaults": defaultSettingsValues(),
			"env":      settingsEnvOverrides(),
		},
	}
}

func (g *Gateway) commandSetSettings(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[runtimeSettingsCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	values := map[string]string{}
	if payload.RequestTimeout != nil {
		value, err := validateRuntimeDuration(*payload.RequestTimeout, time.Second, 24*time.Hour, "request timeout")
		if err != nil {
			return adminResult{}, err
		}
		values[settingRequestTimeout] = value.String()
	}
	if payload.TTFBTimeout != nil {
		value, err := validateRuntimeDuration(*payload.TTFBTimeout, time.Second, time.Hour, "time to first byte timeout")
		if err != nil {
			return adminResult{}, err
		}
		values[settingTTFBTimeout] = value.String()
	}
	if payload.StreamIdleTimeout != nil {
		value, err := validateZeroableRuntimeDuration(*payload.StreamIdleTimeout, time.Second, 30*time.Minute, "stream idle timeout")
		if err != nil {
			return adminResult{}, err
		}
		values[settingStreamIdleTimeout] = value.String()
	}
	if payload.StreamHeartbeatInterval != nil {
		value, err := validateZeroableRuntimeDuration(*payload.StreamHeartbeatInterval, 50*time.Millisecond, 10*time.Minute, "stream heartbeat interval")
		if err != nil {
			return adminResult{}, err
		}
		values[settingStreamHeartbeatInterval] = value.String()
	}
	if payload.MaxAttempts != nil {
		if *payload.MaxAttempts < 1 || *payload.MaxAttempts > 32 {
			return adminResult{}, badRequest("max attempts must be between 1 and 32")
		}
		values[settingMaxAttempts] = strconv.Itoa(*payload.MaxAttempts)
	}
	if payload.CORSOrigins != nil {
		origins, err := normalizeCORSOrigins(*payload.CORSOrigins)
		if err != nil {
			return adminResult{}, err
		}
		values[settingCORSOrigins] = origins
	}
	if payload.AllowProviderServerTools != nil {
		values[settingAllowProviderServerTools] = strconv.FormatBool(*payload.AllowProviderServerTools)
	}
	if payload.UsageRetentionDays != nil {
		if *payload.UsageRetentionDays < 40 || *payload.UsageRetentionDays > 3650 {
			return adminResult{}, badRequest("usage retention days must be between 40 and 3650")
		}
		values[settingUsageRetentionDays] = strconv.Itoa(*payload.UsageRetentionDays)
	}
	if payload.DisableAPIKeyAuth != nil {
		values[settingDisableAPIKeyAuth] = strconv.FormatBool(*payload.DisableAPIKeyAuth)
	}
	if len(values) == 0 {
		return adminResult{}, badRequest("no settings provided")
	}
	if err := g.store.SetRuntimeSettings(ctx, values); err != nil {
		return adminResult{}, internalError(err)
	}
	g.invalidateSettings()
	return okResult(), nil
}

func (g *Gateway) commandResetSettings(ctx context.Context, raw []byte) (adminResult, *commandError) {
	keys := []string{
		settingRequestTimeout,
		settingTTFBTimeout,
		settingStreamIdleTimeout,
		settingStreamHeartbeatInterval,
		settingMaxAttempts,
		settingCORSOrigins,
		settingAllowProviderServerTools,
		settingUsageRetentionDays,
		settingDisableAPIKeyAuth,
	}
	if err := g.store.DeleteRuntimeSettings(ctx, keys); err != nil {
		return adminResult{}, internalError(err)
	}
	g.invalidateSettings()
	return okResult(), nil
}

func validateRuntimeDuration(value string, low, high time.Duration, label string) (time.Duration, *commandError) {
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || parsed < low || parsed > high {
		return 0, badRequest(label + " must be between " + low.String() + " and " + high.String())
	}
	return parsed, nil
}

func validateZeroableRuntimeDuration(value string, low, high time.Duration, label string) (time.Duration, *commandError) {
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil || parsed < 0 || parsed > high || (parsed > 0 && parsed < low) {
		return 0, badRequest(label + " must be 0 or between " + low.String() + " and " + high.String())
	}
	return parsed, nil
}

func normalizeCORSOrigins(raw string) (string, *commandError) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", nil
	}
	origins := make([]string, 0)
	seen := map[string]bool{}
	for _, entry := range strings.Split(text, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if len(entry) > maxCORSOriginChars {
			return "", badRequest("cors origins must be at most " + strconv.Itoa(maxCORSOriginChars) + " characters each")
		}
		parsed, err := url.Parse(entry)
		if err != nil {
			return "", badRequest("invalid cors origin \"" + entry + "\"")
		}
		scheme := strings.ToLower(parsed.Scheme)
		if (scheme != "http" && scheme != "https") || parsed.Host == "" ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
			(parsed.Path != "" && parsed.Path != "/") {
			return "", badRequest("invalid cors origin \"" + entry + "\"")
		}
		origin := scheme + "://" + strings.ToLower(parsed.Host)
		if seen[origin] {
			continue
		}
		seen[origin] = true
		origins = append(origins, origin)
	}
	if len(origins) > maxCORSOrigins {
		return "", badRequest("cors origins must contain at most " + strconv.Itoa(maxCORSOrigins) + " entries")
	}
	return strings.Join(origins, ","), nil
}

func (g *Gateway) commandDeleteCombo(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[deleteComboCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		return adminResult{}, badRequest("name is required")
	}
	if err := g.store.DeleteCombo(ctx, name); err != nil {
		return adminResult{}, internalError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandSetModel(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[setModelCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	providerID := strings.TrimSpace(payload.Provider)
	model := payload.Model
	if providerID == "" || strings.TrimSpace(model.ID) == "" {
		return adminResult{}, badRequest("provider and model are required")
	}
	if err := validateModel(model); err != nil {
		return adminResult{}, err
	}
	if definition, err := g.store.ProviderDefinition(ctx, providerID); err == nil && definition != nil {
		if err := validateGeminiModel(definition.Format, model); err != nil {
			return adminResult{}, err
		}
	}
	if err := g.catalog.Replace(ctx, providerID, model); err != nil {
		return adminResult{}, modelCatalogError(err)
	}
	return okResult(), nil
}

func (g *Gateway) commandUpdateModel(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[updateModelCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	providerID := strings.TrimSpace(payload.Provider)
	modelID := strings.TrimSpace(payload.Model)
	if providerID == "" || modelID == "" {
		return adminResult{}, badRequest("provider and model are required")
	}
	if payload.InputPrice != nil && *payload.InputPrice < 0 {
		return adminResult{}, badRequest("inputPrice must be non-negative")
	}
	if payload.OutputPrice != nil && *payload.OutputPrice < 0 {
		return adminResult{}, badRequest("outputPrice must be non-negative")
	}
	if payload.CachedInputPrice != nil && *payload.CachedInputPrice < 0 {
		return adminResult{}, badRequest("cachedInputPrice must be non-negative")
	}
	if payload.IntelligenceIndex != nil && *payload.IntelligenceIndex < 0 {
		return adminResult{}, badRequest("intelligenceIndex must be non-negative")
	}
	if payload.Speed != nil && *payload.Speed < 0 {
		return adminResult{}, badRequest("speed must be non-negative")
	}
	if payload.ContextWindow != nil && *payload.ContextWindow < 0 {
		return adminResult{}, badRequest("contextWindow must be non-negative")
	}
	if payload.MaxOutputTokens != nil && *payload.MaxOutputTokens < 0 {
		return adminResult{}, badRequest("maxOutputTokens must be non-negative")
	}
	var targetFormat *types.Format
	if payload.TargetFormat != nil {
		value := types.Format(strings.TrimSpace(*payload.TargetFormat))
		if value != "" && !providerFormatSet[value] {
			return adminResult{}, badRequest("invalid targetFormat \"" + string(value) + "\"")
		}
		targetFormat = &value
	}
	if payload.Capabilities != nil && len(*payload.Capabilities) > 32 {
		return adminResult{}, badRequest("capabilities must contain at most 32 entries")
	}
	if definition, err := g.store.ProviderDefinition(ctx, providerID); err == nil && definition != nil {
		checkModel := provider.Model{ID: modelID}
		if targetFormat != nil {
			checkModel.TargetFormat = *targetFormat
		}
		if payload.UpstreamID != nil {
			checkModel.UpstreamID = *payload.UpstreamID
		}
		if err := validateGeminiModel(definition.Format, checkModel); err != nil {
			return adminResult{}, err
		}
	}

	patch := catalog.Patch{
		Name:              payload.Name,
		UpstreamID:        payload.UpstreamID,
		Kind:              payload.Kind,
		TargetFormat:      targetFormat,
		Capabilities:      payload.Capabilities,
		InputPrice:        payload.InputPrice,
		OutputPrice:       payload.OutputPrice,
		CachedInputPrice:  payload.CachedInputPrice,
		IntelligenceIndex: payload.IntelligenceIndex,
		Speed:             payload.Speed,
		ContextWindow:     payload.ContextWindow,
		MaxOutputTokens:   payload.MaxOutputTokens,
		ManualOverride:    payload.ManualOverride,
	}
	if _, err := g.catalog.Edit(ctx, providerID, modelID, patch); err != nil {
		return adminResult{}, modelCatalogError(err)
	}
	return okResult(), nil
}

func modelCatalogError(err error) *commandError {
	if errors.Is(err, catalog.ErrProviderNotFound) || errors.Is(err, catalog.ErrModelNotFound) {
		return notFound(err.Error())
	}
	return internalError(err)
}

func (g *Gateway) commandUsage(ctx context.Context, raw []byte) (adminResult, *commandError) {
	payload, failure := decodeCommand[usageCommand](raw)
	if failure != nil {
		return adminResult{}, failure
	}
	since := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	if payload.Since.value != nil {
		since = payload.Since.value.UnixMilli()
	}
	var keyID *int64
	if payload.ClientKeyID > 0 {
		keyID = &payload.ClientKeyID
	}
	totals, err := g.store.UsageTotalsSince(ctx, since, keyID)
	if err != nil {
		return adminResult{}, internalError(err)
	}
	limit := payload.Limit
	if limit <= 0 {
		limit = defaultUsageLimit
	}
	if limit > maxUsageLimit {
		limit = maxUsageLimit
	}
	events, err := g.store.RecentUsage(ctx, since, keyID, limit)
	if err != nil {
		return adminResult{}, internalError(err)
	}
	return adminResult{Status: http.StatusOK, Body: map[string]any{"totals": totals, "events": events}}, nil
}

func (g *Gateway) providerDefined(ctx context.Context, providerID string) bool {
	registry, err := g.registryFor(ctx)
	if err != nil {
		return false
	}
	return registry.Provider(providerID) != nil
}

func decodeCommand[T any](raw []byte) (T, *commandError) {
	var payload T
	if err := json.Unmarshal(raw, &payload); err != nil {
		return payload, badRequest("invalid JSON body: " + err.Error())
	}
	return payload, nil
}

func normalizeProvider(definition *provider.Provider) *commandError {
	definition.ID = strings.TrimSpace(definition.ID)
	definition.Alias = strings.TrimSpace(definition.Alias)
	definition.BaseURL = strings.TrimSpace(definition.BaseURL)
	if definition.ID == "" || definition.BaseURL == "" {
		return badRequest("provider id and baseUrl are required")
	}
	if !providerSlug.MatchString(definition.ID) {
		return badRequest("provider id must match ^[a-z0-9][a-z0-9-]*$")
	}
	if definition.Alias != "" && !providerSlug.MatchString(definition.Alias) {
		return badRequest("provider alias must match ^[a-z0-9][a-z0-9-]*$")
	}
	if err := validateBaseURL(definition.BaseURL); err != nil {
		return badRequest(err.Error())
	}
	if definition.Format == "" {
		definition.Format = types.FormatOpenAI
	} else if !providerFormatSet[definition.Format] {
		return badRequest("invalid provider format \"" + string(definition.Format) + "\"")
	}
	definition.Auth.Scheme = strings.ToLower(strings.TrimSpace(definition.Auth.Scheme))
	if definition.Auth.Scheme != "" && definition.Auth.Scheme != "bearer" && definition.Auth.Scheme != "raw" {
		return badRequest("invalid auth scheme \"" + definition.Auth.Scheme + "\"")
	}
	for _, model := range definition.Models {
		if err := validateModel(model); err != nil {
			return err
		}
		if err := validateGeminiModel(definition.Format, model); err != nil {
			return err
		}
	}
	return nil
}

func validateGeminiModel(format types.Format, model provider.Model) *commandError {
	target := model.TargetFormat
	if target == "" {
		target = format
	}
	if target != types.FormatGemini {
		return nil
	}
	if !executor.ValidGeminiModel(model.ID) {
		return badRequest("gemini model id \"" + model.ID + "\" is not supported")
	}
	if model.UpstreamID != "" && !executor.ValidGeminiModel(model.UpstreamID) {
		return badRequest("gemini upstreamId \"" + model.UpstreamID + "\" is not supported")
	}
	return nil
}

func validateModel(model provider.Model) *commandError {
	if strings.TrimSpace(model.ID) == "" {
		return badRequest("model id is required")
	}
	if model.TargetFormat != "" && !providerFormatSet[model.TargetFormat] {
		return badRequest("invalid targetFormat \"" + string(model.TargetFormat) + "\"")
	}
	if model.InputPrice < 0 {
		return badRequest("inputPrice must be non-negative")
	}
	if model.OutputPrice < 0 {
		return badRequest("outputPrice must be non-negative")
	}
	if model.CachedInputPrice < 0 {
		return badRequest("cachedInputPrice must be non-negative")
	}
	if model.IntelligenceIndex < 0 {
		return badRequest("intelligenceIndex must be non-negative")
	}
	if model.Speed < 0 {
		return badRequest("speed must be non-negative")
	}
	if model.ContextWindow < 0 {
		return badRequest("contextWindow must be non-negative")
	}
	if model.MaxOutputTokens < 0 {
		return badRequest("maxOutputTokens must be non-negative")
	}
	if len(model.Capabilities) > 32 {
		return badRequest("capabilities must contain at most 32 entries")
	}
	return nil
}

func validateBaseURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return errors.New("baseUrl must be an http(s) URL")
	}
	return nil
}

func validateNonNegative(name string, value *float64) *commandError {
	if value != nil && *value < 0 {
		return badRequest(name + " must be non-negative")
	}
	return nil
}

func validateNonNegativeInt(name string, value *int) *commandError {
	if value != nil && *value < 0 {
		return badRequest(name + " must be non-negative")
	}
	return nil
}

func trimmedStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if text := strings.TrimSpace(value); text != "" {
			out = append(out, text)
		}
	}
	return out
}

func badRequest(message string) *commandError {
	return &commandError{Status: http.StatusBadRequest, Message: message}
}

func notFound(message string) *commandError {
	return &commandError{Status: http.StatusNotFound, Message: message}
}

func internalError(err error) *commandError {
	return &commandError{Status: http.StatusInternalServerError, Message: err.Error()}
}

func okResult() adminResult {
	return adminResult{Status: http.StatusOK, Body: map[string]any{"ok": true}}
}

func timePtrField(value any) *time.Time {
	switch typed := value.(type) {
	case float64:
		if typed <= 0 {
			return nil
		}
		parsed := time.UnixMilli(int64(typed))
		return &parsed
	case string:
		parsed, err := time.Parse(time.RFC3339, typed)
		if err != nil {
			return nil
		}
		return &parsed
	}
	return nil
}
