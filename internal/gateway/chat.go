package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math/rand/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"llmgate/internal/auth"
	"llmgate/internal/executor"
	"llmgate/internal/provider"
	"llmgate/internal/store"
	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

const (
	maxBodyBytes    = 32 << 20
	maxJSONNodes    = 200_000
	maxJSONDepth    = 64
	maxModelIDBytes = 256
)

var errJSONTooComplex = errors.New("request body is too complex")

func readJSONBody(w http.ResponseWriter, r *http.Request) (map[string]any, error) {
	defer r.Body.Close()
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	if err != nil {
		return nil, errors.New("invalid JSON body: " + err.Error())
	}
	if _, _, err := scanJSON(data); err != nil {
		return nil, err
	}
	var body map[string]any
	if err := json.Unmarshal(data, &body); err != nil {
		return nil, errors.New("invalid JSON body: " + err.Error())
	}
	return body, nil
}

func scanJSON(data []byte) (int64, bool, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	nodes := 0
	depth := 0
	for {
		token, err := decoder.Token()
		if err != nil {
			return decoder.InputOffset(), false, nil
		}
		nodes++
		if nodes > maxJSONNodes {
			return 0, false, errJSONTooComplex
		}
		delim, isDelim := token.(json.Delim)
		if isDelim {
			switch delim {
			case '{', '[':
				depth++
				if depth > maxJSONDepth {
					return 0, false, errJSONTooComplex
				}
			case '}', ']':
				depth--
			}
		}
		if depth == 0 && (!isDelim || delim == '}' || delim == ']') {
			return decoder.InputOffset(), true, nil
		}
	}
}

func (g *Gateway) handleChat(w http.ResponseWriter, r *http.Request, source types.Format) {
	settings := g.currentSettings()
	if settings.RequestTimeout > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), settings.RequestTimeout)
		defer cancel()
		r = r.WithContext(ctx)
	}

	info := &requestInfo{
		id:        newRequestID(),
		start:     time.Now(),
		source:    source,
		sessionID: sessionID(r),
		settings:  settings,
	}
	w.Header().Set("x-llmgate-request-id", info.id)
	w.Header().Set("x-llmgate-attempts", "0")

	identity, ok := g.authenticate(r)
	if !ok {
		writeError(w, http.StatusUnauthorized, "invalid API key", source)
		return
	}
	info.identity = identity

	body, err := readJSONBody(w, r)
	if err != nil {
		g.recordUsage(info, http.StatusBadRequest, tokens.Usage{}, err.Error())
		writeError(w, http.StatusBadRequest, err.Error(), source)
		return
	}

	model, _ := body["model"].(string)
	if model == "" {
		g.recordUsage(info, http.StatusBadRequest, tokens.Usage{}, "model is required")
		writeError(w, http.StatusBadRequest, "model is required", source)
		return
	}
	if len(model) > maxModelIDBytes {
		g.recordUsage(info, http.StatusBadRequest, tokens.Usage{}, "model id is too long")
		writeError(w, http.StatusBadRequest, "model id is too long", source)
		return
	}
	stream, _ := body["stream"].(bool)
	info.model = model
	info.stream = stream
	affinity := cacheAffinity(r, body, identity)

	routes, strategy, err := g.resolveCandidates(r.Context(), model, source)
	if err != nil {
		status := http.StatusNotFound
		g.recordUsage(info, status, tokens.Usage{}, err.Error())
		writeError(w, status, err.Error(), source)
		return
	}
	info.strategy = strategy
	routes = filterAllowedRoutes(routes, model, identity)
	if len(routes) == 0 {
		message := "model \"" + model + "\" is not allowed for this client key"
		g.recordUsage(info, http.StatusForbidden, tokens.Usage{}, message)
		writeError(w, http.StatusForbidden, message, source)
		return
	}
	routes = filterBudgetedRoutes(routes, identity)
	if len(routes) == 0 {
		message := "model \"" + model + "\" is not in the provider catalog and cannot be used with a monthly budget"
		g.recordUsage(info, http.StatusBadRequest, tokens.Usage{}, message)
		writeError(w, http.StatusBadRequest, message, source)
		return
	}
	if rejectProviderTools(routes, body, settings.AllowProviderServerTools) {
		message := "provider-side tools are not supported for this model"
		g.recordUsage(info, http.StatusBadRequest, tokens.Usage{}, message)
		writeError(w, http.StatusBadRequest, message, source)
		return
	}
	info.promptEstimate = tokens.EstimatePrompt(body)
	requestedCompletion := requestedCompletionBudget(body)
	reservationID, allowedCompletion, status, message, ok := g.reserveClientQuota(r.Context(), identity.key, estimateQuota(routes, info.promptEstimate, requestedCompletion))
	if !ok {
		g.recordUsage(info, status, tokens.Usage{}, message)
		writeError(w, status, message, source)
		return
	}
	info.quotaKey = identity.key
	info.quotaID = reservationID
	info.completionBudget = allowedCompletion
	routes = contextRoutes(routes, info.promptEstimate)
	routes = g.filterHealthyRoutes(routes)
	w.Header().Set("x-llmgate-strategy", strategy)

	lastStatus := 0
	lastMessage := ""
	streamSession := &streamSession{lastWrite: time.Now()}
	stopHeartbeat := func() {}
	if stream {
		if flusher, ok := w.(http.Flusher); ok {
			stopHeartbeat = startStreamHeartbeat(w, flusher, streamSession, settings.StreamHeartbeatInterval, func() {
				if streamSession.started {
					return
				}
				w.Header().Set("x-llmgate-attempts", strconv.FormatInt(info.attemptCount.Load(), 10))
				w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
				w.Header().Set("Cache-Control", "no-cache, no-transform")
				w.Header().Set("Connection", "keep-alive")
				w.Header().Set("X-Accel-Buffering", "no")
				w.WriteHeader(http.StatusOK)
				streamSession.started = true
			})
		}
	}
	defer stopHeartbeat()
	var previous *provider.Route
	for index, route := range routes {
		info.route = route
		info.fallback = index > 0
		if index > 0 && previous != nil {
			info.fallbackFrom = previous.UpstreamID
			streamSession.setHeader(w, "x-llmgate-fallback-from", info.fallbackFrom)
		}
		status, message, tokens, served := g.tryRoute(w, r, source, route, body, stream, index > 0, affinity, info, streamSession)
		if served {
			if info.streamBroken {
				combined, continued := g.continueBrokenStream(w, r, source, body, routes[index:], affinity, info, streamSession)
				if continued {
					stopHeartbeat()
					g.recordUsage(info, http.StatusOK, combined, "")
					return
				}
				streamStatus := http.StatusBadGateway
				streamMessage := "upstream stream interrupted"
				if info.streamError != nil {
					streamMessage = info.streamError.Error()
				}
				if isDeadlineExceeded(r.Context()) {
					streamStatus = http.StatusGatewayTimeout
					streamMessage = "gateway timeout"
				}
				stopHeartbeat()
				writeStreamError(w, source, streamStatus, streamMessage)
				if flusher, ok := w.(http.Flusher); ok {
					flusher.Flush()
				}
				g.recordUsage(info, streamStatus, info.streamUsage, streamMessage)
				return
			}
			stopHeartbeat()
			g.recordUsage(info, status, tokens, message)
			return
		}
		if isDeadlineExceeded(r.Context()) {
			lastStatus = http.StatusGatewayTimeout
			lastMessage = "gateway timeout"
			break
		}
		if isClientGone(r.Context()) {
			lastStatus = 499
			lastMessage = "request aborted"
			break
		}
		if status != 0 {
			lastStatus = status
			lastMessage = message
		}
		previous = route
	}

	if isDeadlineExceeded(r.Context()) {
		lastStatus = http.StatusGatewayTimeout
		lastMessage = "gateway timeout"
		info.lastClass = errorClassTimeout
	} else if lastStatus == 0 {
		switch {
		case settings.MaxAttempts > 0 && info.attemptCount.Load() >= int64(settings.MaxAttempts):
			lastStatus = http.StatusServiceUnavailable
			lastMessage = "upstream attempt budget exhausted"
		case len(routes) > 0 && info.attemptCount.Load() == 0:
			lastStatus = http.StatusServiceUnavailable
			lastMessage = "all routes are cooling down"
		default:
			lastStatus = http.StatusNotFound
			lastMessage = "model not found"
		}
	}
	stopHeartbeat()
	if info.lastClass != "" {
		w.Header().Set("x-llmgate-error-class", string(info.lastClass))
	}
	if info.lastRetryAfter > 0 {
		seconds := int((info.lastRetryAfter + time.Second - 1) / time.Second)
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
	}
	g.recordUsage(info, lastStatus, tokens.Usage{}, lastMessage)
	if streamSession.started {
		writeStreamError(w, source, lastStatus, lastMessage)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		return
	}
	writeError(w, lastStatus, lastMessage, source)
}

func (g *Gateway) tryRoute(w http.ResponseWriter, r *http.Request, source types.Format, route *provider.Route, body map[string]any, stream, fallback bool, affinity string, info *requestInfo, session *streamSession) (int, string, tokens.Usage, bool) {
	if !g.claimRoute(route) {
		return 0, "", tokens.Usage{}, false
	}
	defer g.clearProbe(route)
	attempts, err := g.providerKeyCount(r.Context(), route.Provider.ID)
	if err != nil {
		return http.StatusServiceUnavailable, err.Error(), tokens.Usage{}, false
	}
	if attempts == 0 {
		return http.StatusServiceUnavailable, errNoProviderKeys(route.Provider.ID).Error(), tokens.Usage{}, false
	}

	translated, err := g.translator.TranslateRequest(source, route.Target, route.UpstreamID, body, stream)
	if err != nil {
		return http.StatusInternalServerError, err.Error(), tokens.Usage{}, false
	}
	if info.completionBudget > 0 {
		clampTranslatedTokens(translated, info.completionBudget, route.Target)
	}
	translated["model"] = route.UpstreamID

	upstreamStream := stream || (route.Provider.ForceStream && route.Target == types.FormatOpenAI)
	if upstreamStream && !stream {
		translated = shallowCopy(translated)
		translated["stream"] = true
	}

	promptEstimate := info.promptEstimate
	if promptEstimate <= 0 {
		promptEstimate = tokens.EstimatePrompt(body)
	}

	lastStatus := 0
	lastMessage := ""
	lastDecision := fallbackDecision{}
	tried := map[string]bool{}

	for keyAttempt := 0; keyAttempt < attempts; keyAttempt++ {
		if isClientGone(r.Context()) {
			return 499, "request aborted", tokens.Usage{}, true
		}
		if isDeadlineExceeded(r.Context()) {
			return http.StatusGatewayTimeout, "gateway timeout", tokens.Usage{}, false
		}
		if info.attemptCount.Load() >= int64(info.settings.MaxAttempts) {
			break
		}
		account, err := g.acquireAccount(r.Context(), route.Provider.ID, affinity, tried)
		if err != nil {
			if lastStatus == 0 {
				lastStatus = http.StatusServiceUnavailable
				lastMessage = err.Error()
			}
			break
		}
		if tried[account.ID] {
			break
		}
		tried[account.ID] = true

		stopKeys := false
		for retry := 0; ; retry++ {
			if isClientGone(r.Context()) {
				return 499, "request aborted", tokens.Usage{}, true
			}
			if isDeadlineExceeded(r.Context()) {
				return http.StatusGatewayTimeout, "gateway timeout", tokens.Usage{}, false
			}
			if info.attemptCount.Load() >= int64(info.settings.MaxAttempts) {
				break
			}

			attemptNo := info.attemptCount.Add(1)
			session.setHeader(w, "x-llmgate-attempts", strconv.FormatInt(attemptNo, 10))
			attemptStart := time.Now()

			result, err := g.upstream.Do(r.Context(), &executor.Request{
				Provider:    route.Provider,
				Transport:   route.Transport,
				Target:      route.Target,
				Model:       route.Model,
				Body:        translated,
				Stream:      upstreamStream,
				Account:     &auth.Account{ID: account.ID, Key: account.Key},
				TTFBTimeout: info.settings.TTFBTimeout,
			})
			if err != nil {
				if isDeadlineExceeded(r.Context()) {
					recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusGatewayTimeout, "stop", errorClassTimeout, 0, "gateway timeout")
					return http.StatusGatewayTimeout, "gateway timeout", tokens.Usage{}, false
				}
				if isClientGone(r.Context()) {
					recordAttempt(info, route, account.ID, attemptStart, 0, 499, "cancelled", errorClassCancelled, 0, "")
					return 499, "request aborted", tokens.Usage{}, true
				}
				if errors.Is(err, executor.ErrInvalidModel) {
					info.lastClass = errorClassModel
					recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusBadRequest, "stop", errorClassModel, 0, "invalid model id")
					return http.StatusBadRequest, "invalid model id", tokens.Usage{}, false
				}
				if errors.Is(err, executor.ErrRedirectRefused) {
					recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusBadGateway, "stop", "", 0, "upstream redirect refused")
					return http.StatusBadGateway, "upstream redirect refused", tokens.Usage{}, false
				}
				decision := fallbackDecision{
					Class:         errorClassTransient,
					Fallback:      true,
					Cooldown:      cooldownKeyTransient,
					RouteCooldown: cooldownRoute,
					RetrySameKey:  true,
				}
				lastStatus = http.StatusBadGateway
				lastMessage = err.Error()
				lastDecision = decision
				info.lastClass = decision.Class
				recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusBadGateway, "retry", decision.Class, 0, err.Error())
				g.coolAccount(r.Context(), route.Provider.ID, account.ID, decision.Cooldown, false)
				if decision.RouteCooldown > 0 {
					g.failRoute(route, decision.RouteCooldown)
				}
				if g.routeOpen(route) {
					stopKeys = true
					break
				}
				if retry < 1 {
					delay := retryDelay(decision, retry)
					if g.canWait(r.Context(), delay) && sleepContext(r.Context(), delay) {
						continue
					}
				}
				break
			}
			ttfb := time.Since(attemptStart)

			if result.Status >= 200 && result.Status < 300 {
				if stream {
					var used tokens.Usage
					var committed bool
					var relayErr error
					if result.JSON != nil {
						used, relayErr = g.relayJSONStream(w, session, route, source, result.JSON, fallback, promptEstimate, streamIncludesUsage(body))
						committed = relayErr == nil || session.contentSent
					} else {
						used, committed, relayErr = g.relayStream(w, r, result.Body, route, result.Header, source, promptEstimate, fallback, info.settings.StreamIdleTimeout, session)
					}
					if committed {
						clientGone := isClientGone(r.Context())
						outcome := "success"
						message := ""
						if relayErr != nil {
							outcome = "stream_error"
							message = relayErr.Error()
							switch {
							case clientGone:
								outcome = "cancelled"
								message = ""
							case isDeadlineExceeded(r.Context()):
								outcome = "stop"
								message = "gateway timeout"
							default:
								g.coolAccount(r.Context(), route.Provider.ID, account.ID, cooldownKeyTransient, false)
								g.failRoute(route, cooldownRoute)
							}
						} else {
							g.succeedAccount(r.Context(), route.Provider.ID, account.ID)
							g.succeedRoute(route)
						}
						recordAttempt(info, route, account.ID, attemptStart, ttfb, http.StatusOK, outcome, "", 0, message)
						if relayErr != nil && !clientGone {
							info.streamBroken = true
							info.streamError = relayErr
							info.streamUsage = used
						}
						return http.StatusOK, "", used, true
					}
					if relayErr != nil {
						if isDeadlineExceeded(r.Context()) {
							recordAttempt(info, route, account.ID, attemptStart, ttfb, http.StatusGatewayTimeout, "stop", errorClassTimeout, 0, "gateway timeout")
							return http.StatusGatewayTimeout, "gateway timeout", tokens.Usage{}, false
						}
						if isClientGone(r.Context()) {
							recordAttempt(info, route, account.ID, attemptStart, ttfb, 499, "cancelled", errorClassCancelled, 0, "")
							return 499, "request aborted", tokens.Usage{}, true
						}
						decision := fallbackDecision{
							Class:         errorClassTransient,
							Fallback:      true,
							Cooldown:      cooldownKeyTransient,
							RouteCooldown: cooldownRoute,
							RetrySameKey:  true,
						}
						lastStatus = http.StatusBadGateway
						lastMessage = relayErr.Error()
						lastDecision = decision
						info.lastClass = decision.Class
						recordAttempt(info, route, account.ID, attemptStart, ttfb, http.StatusBadGateway, "retry", decision.Class, 0, relayErr.Error())
						g.coolAccount(r.Context(), route.Provider.ID, account.ID, decision.Cooldown, false)
						g.failRoute(route, decision.RouteCooldown)
						if g.routeOpen(route) {
							stopKeys = true
							break
						}
						if retry < 1 {
							delay := retryDelay(decision, retry)
							if g.canWait(r.Context(), delay) && sleepContext(r.Context(), delay) {
								continue
							}
						}
						break
					}
					g.succeedAccount(r.Context(), route.Provider.ID, account.ID)
					g.succeedRoute(route)
					recordAttempt(info, route, account.ID, attemptStart, ttfb, http.StatusOK, "success", "", 0, "")
					return http.StatusOK, "", used, true
				}

				payload := result.JSON
				if upstreamStream && payload == nil {
					payload, err = executor.ReadOpenAIStream(result.Body)
					result.Body.Close()
					if err != nil {
						decision := fallbackDecision{
							Class:         errorClassTransient,
							Fallback:      true,
							Cooldown:      cooldownKeyTransient,
							RouteCooldown: cooldownRoute,
							RetrySameKey:  true,
						}
						lastStatus = http.StatusBadGateway
						lastMessage = "invalid SSE response from upstream"
						lastDecision = decision
						info.lastClass = decision.Class
						recordAttempt(info, route, account.ID, attemptStart, ttfb, http.StatusBadGateway, "retry", decision.Class, 0, lastMessage)
						g.coolAccount(r.Context(), route.Provider.ID, account.ID, decision.Cooldown, false)
						g.failRoute(route, decision.RouteCooldown)
						if g.routeOpen(route) {
							stopKeys = true
							break
						}
						if retry < 1 {
							delay := retryDelay(decision, retry)
							if g.canWait(r.Context(), delay) && sleepContext(r.Context(), delay) {
								continue
							}
						}
						break
					}
				} else if result.Body != nil {
					result.Body.Close()
				}

				used := tokens.FromPayload(route.Target, payload)
				if used.Prompt == 0 {
					used.Prompt = promptEstimate
					used.Estimated = true
				}
				g.succeedAccount(r.Context(), route.Provider.ID, account.ID)
				g.succeedRoute(route)
				recordAttempt(info, route, account.ID, attemptStart, ttfb, http.StatusOK, "success", "", 0, "")
				copyUpstreamHeaders(w, result.Header)
				w.Header().Set("x-llmgate-provider", route.Provider.ID)
				w.Header().Set("x-llmgate-model", route.UpstreamID)
				if fallback {
					w.Header().Set("x-llmgate-fallback", "true")
				}
				if err := g.writeChatResponse(w, source, route, payload); err != nil {
					return http.StatusBadGateway, err.Error(), tokens.Usage{}, false
				}
				return http.StatusOK, "", used, true
			}

			message := readUpstreamError(result.Body, result.Status)
			result.Body.Close()
			decision := classifyUpstreamResponse(result.Status, message, result.Header, time.Now())
			lastStatus = result.Status
			lastMessage = message
			lastDecision = decision
			info.lastClass = decision.Class
			if decision.RetryAfter > 0 {
				info.lastRetryAfter = decision.RetryAfter
			}

			outcome := "retry"
			if decision.RequestScoped || !decision.Fallback {
				outcome = "stop"
			}
			recordAttempt(info, route, account.ID, attemptStart, ttfb, result.Status, outcome, decision.Class, decision.RetryAfter, message)
			if decision.RequestScoped || !decision.Fallback {
				return result.Status, message, tokens.Usage{}, false
			}
			if decision.Class == errorClassContext || decision.Class == errorClassContent {
				stopKeys = true
				break
			}
			if decision.Class == errorClassModel {
				stopKeys = true
				if decision.RouteCooldown > 0 {
					g.failRoute(route, decision.RouteCooldown)
				}
				break
			}
			if decision.Cooldown > 0 {
				g.coolAccount(r.Context(), route.Provider.ID, account.ID, decision.Cooldown, decision.Backoff)
			}
			if decision.RouteCooldown > 0 {
				g.failRoute(route, decision.RouteCooldown)
			}
			if (decision.Class == errorClassTransient || decision.Class == errorClassTimeout) && g.routeOpen(route) {
				stopKeys = true
				break
			}
			if decision.RetrySameKey && retry < 1 {
				delay := retryDelay(decision, retry)
				wait := decision.Class != errorClassRate || decision.RetryAfter <= 5*time.Second
				if wait && g.canWait(r.Context(), delay) {
					if sleepContext(r.Context(), delay) {
						continue
					}
					if isDeadlineExceeded(r.Context()) {
						return http.StatusGatewayTimeout, "gateway timeout", tokens.Usage{}, false
					}
					return 499, "request aborted", tokens.Usage{}, true
				}
			}
			break
		}
		if stopKeys {
			break
		}
	}

	if lastStatus == 0 {
		return 0, "", tokens.Usage{}, false
	}
	if lastDecision.RetryAfter > 0 {
		info.lastRetryAfter = lastDecision.RetryAfter
	}
	return lastStatus, lastMessage, tokens.Usage{}, false
}

func recordAttempt(info *requestInfo, route *provider.Route, accountID string, start time.Time, ttfb time.Duration, status int, outcome string, class errorClass, retryAfter time.Duration, message string) {
	if info == nil {
		return
	}
	var keyID *int64
	if id, err := strconv.ParseInt(accountID, 10, 64); err == nil {
		keyID = &id
	}
	event := store.AttemptEvent{
		RequestID:    info.id,
		Attempt:      int(info.attemptCount.Load()),
		ProviderID:   route.Provider.ID,
		Model:        route.UpstreamID,
		KeyID:        keyID,
		Status:       status,
		Outcome:      outcome,
		ErrorClass:   string(class),
		LatencyMS:    time.Since(start).Milliseconds(),
		TTFBMS:       ttfb.Milliseconds(),
		RetryAfterMS: retryAfter.Milliseconds(),
		CreatedAt:    start.UnixMilli(),
	}
	if message != "" {
		event.Error = &message
	}
	info.attempts = append(info.attempts, event)
}

func retryDelay(decision fallbackDecision, retry int) time.Duration {
	if decision.RetryAfter > 0 {
		return decision.RetryAfter + time.Duration(rand.Int64N(int64(250*time.Millisecond)))
	}
	base := 250 * time.Millisecond
	limit := 4 * time.Second
	if decision.Class == errorClassRate {
		base = time.Second
		limit = 8 * time.Second
	}
	delay := base * time.Duration(1<<retry)
	if delay > limit {
		delay = limit
	}
	return 100*time.Millisecond + time.Duration(rand.Int64N(int64(delay)))
}

func (g *Gateway) canWait(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < delay+500*time.Millisecond {
		return false
	}
	return true
}

func sleepContext(ctx context.Context, delay time.Duration) bool {
	if delay <= 0 {
		return true
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (g *Gateway) writeChatResponse(w http.ResponseWriter, source types.Format, route *provider.Route, payload map[string]any) error {
	translated, err := g.translator.TranslateJSON(route.Target, source, payload)
	if err != nil {
		return err
	}

	if source == types.FormatOpenAI {
		if _, ok := translated["object"]; !ok {
			translated["object"] = "chat.completion"
		}
		if _, ok := translated["created"]; !ok {
			translated["created"] = 0
		}
		delete(translated, "prompt_filter_results")
		if choices, ok := translated["choices"].([]any); ok {
			for _, raw := range choices {
				if choice, ok := raw.(map[string]any); ok {
					delete(choice, "content_filter_results")
					fixFinishReason(choice)
				}
			}
		}
	}

	writeJSON(w, http.StatusOK, translated)
	return nil
}

func fixFinishReason(choice map[string]any) {
	message, ok := choice["message"].(map[string]any)
	if !ok {
		return
	}
	toolCalls, ok := message["tool_calls"].([]any)
	if !ok || len(toolCalls) == 0 {
		return
	}
	if reason, _ := choice["finish_reason"].(string); reason != "tool_calls" {
		choice["finish_reason"] = "tool_calls"
	}
}

func readUpstreamError(body io.ReadCloser, status int) string {
	if body == nil {
		return ""
	}
	data, _ := io.ReadAll(io.LimitReader(body, 64<<10))
	return upstreamErrorMessage(data, status)
}

func copyUpstreamHeaders(w http.ResponseWriter, header http.Header) {
	for name, values := range header {
		lower := strings.ToLower(name)
		if lower == "retry-after" || lower == "x-should-retry" || strings.HasPrefix(lower, "anthropic-ratelimit-") {
			for _, value := range values {
				w.Header().Add(name, value)
			}
		}
	}
}

func shallowCopy(body map[string]any) map[string]any {
	copied := make(map[string]any, len(body))
	for key, value := range body {
		copied[key] = value
	}
	return copied
}
