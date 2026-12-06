package gateway

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"time"

	"llmgate/internal/auth"
	"llmgate/internal/executor"
	"llmgate/internal/provider"
	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func canContinueStream(session *streamSession) bool {
	return session != nil && session.contentSent && !session.disqualified && session.partial.Len() > 0
}

func (g *Gateway) continueBrokenStream(w http.ResponseWriter, r *http.Request, source types.Format, body map[string]any, routes []*provider.Route, affinity string, info *requestInfo, session *streamSession) (tokens.Usage, bool) {
	if !canContinueStream(session) {
		return tokens.Usage{}, false
	}

	combined := info.streamUsage
	for _, route := range routes {
		if g.routeOpen(route) {
			continue
		}

		strategy := continuationStrategy(route)
		emitted := len(session.partial.String()) / 4
		if info.streamUsage.Completion > emitted {
			emitted = info.streamUsage.Completion
		}
		if emitted < 1 {
			emitted = 1
		}
		continuationBody, ok := buildContinuationBody(source, body, session.partial.String(), strategy, emitted)
		if !ok {
			return combined, false
		}
		translated, err := g.translator.TranslateRequest(source, route.Target, route.UpstreamID, continuationBody, true)
		if err != nil {
			continue
		}
		translated["model"] = route.UpstreamID
		translated["stream"] = true

		attempts, err := g.providerKeyCount(r.Context(), route.Provider.ID)
		if err != nil || attempts == 0 {
			continue
		}
		promptEstimate := tokens.EstimatePrompt(continuationBody)
		tried := map[string]bool{}

		for keyAttempt := 0; keyAttempt < attempts; keyAttempt++ {
			if isClientGone(r.Context()) || isDeadlineExceeded(r.Context()) {
				return combined, false
			}
			if info.attemptCount.Load() >= int64(info.settings.MaxAttempts) {
				return combined, false
			}
			account, err := g.acquireAccount(r.Context(), route.Provider.ID, affinity, tried)
			if err != nil {
				break
			}
			if tried[account.ID] {
				break
			}
			tried[account.ID] = true

			info.attemptCount.Add(1)
			attemptStart := time.Now()
			result, err := g.upstream.Do(r.Context(), &executor.Request{
				Provider:    route.Provider,
				Transport:   route.Transport,
				Target:      route.Target,
				Model:       route.Model,
				Body:        translated,
				Stream:      true,
				Account:     &auth.Account{ID: account.ID, Key: account.Key},
				TTFBTimeout: info.settings.TTFBTimeout,
			})
			if err != nil {
				if isClientGone(r.Context()) || isDeadlineExceeded(r.Context()) {
					return combined, false
				}
				decision := fallbackDecision{
					Class:         errorClassTransient,
					Fallback:      true,
					Cooldown:      cooldownKeyTransient,
					RouteCooldown: cooldownRoute,
				}
				info.lastClass = decision.Class
				recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusBadGateway, "retry", decision.Class, 0, err.Error())
				g.coolAccount(r.Context(), route.Provider.ID, account.ID, decision.Cooldown, false)
				g.failRoute(route, decision.RouteCooldown)
				break
			}
			if result.Status < 200 || result.Status >= 300 {
				message := readUpstreamError(result.Body, result.Status)
				result.Body.Close()
				if isClientGone(r.Context()) || isDeadlineExceeded(r.Context()) {
					return combined, false
				}
				decision := classifyUpstreamResponse(result.Status, message, result.Header, time.Now())
				info.lastClass = decision.Class
				outcome := "retry"
				if decision.RequestScoped || !decision.Fallback {
					outcome = "stop"
				}
				recordAttempt(info, route, account.ID, attemptStart, 0, result.Status, outcome, decision.Class, decision.RetryAfter, message)
				if decision.RetryAfter > 0 {
					info.lastRetryAfter = decision.RetryAfter
				}
				if decision.Cooldown > 0 {
					g.coolAccount(r.Context(), route.Provider.ID, account.ID, decision.Cooldown, decision.Backoff)
				}
				if decision.RouteCooldown > 0 {
					g.failRoute(route, decision.RouteCooldown)
				}
				if decision.RetryAfter > 0 && decision.RetryAfter <= 5*time.Second && g.canWait(r.Context(), decision.RetryAfter) {
					sleepContext(r.Context(), decision.RetryAfter)
				}
				if decision.Class == errorClassContext || decision.Class == errorClassContent || decision.Class == errorClassModel {
					break
				}
				if decision.RequestScoped || !decision.Fallback {
					break
				}
				continue
			}

			baseCompletion := combined.Completion
			used, wrote, relayErr := g.relayContinuation(w, r, result.Body, route, source, promptEstimate, baseCompletion, streamIncludesUsage(body), info.settings.StreamIdleTimeout, session)
			combined = addUsage(combined, used)
			info.streamUsage = combined
			if relayErr == nil && wrote {
				g.succeedAccount(r.Context(), route.Provider.ID, account.ID)
				g.succeedRoute(route)
				recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusOK, "success", "", 0, "")
				if routeHealthKey(info.route) != routeHealthKey(route) {
					info.fallback = true
				}
				info.route = route
				return combined, true
			}
			if relayErr == nil {
				relayErr = errors.New("continuation produced no content")
			}
			if isClientGone(r.Context()) || isDeadlineExceeded(r.Context()) {
				return combined, false
			}

			info.lastClass = errorClassTransient
			recordAttempt(info, route, account.ID, attemptStart, 0, http.StatusOK, "stream_error", errorClassTransient, 0, relayErr.Error())
			g.failRoute(route, cooldownRoute)
			if !wrote {
				continue
			}
			break
		}
	}
	return combined, false
}

const continuationInstruction = "Continue the assistant response exactly where it stopped. Do not repeat or summarize text already written. Do not add a preamble. Return only the remaining text."

func buildContinuationBody(source types.Format, body map[string]any, partial, strategy string, emitted int) (map[string]any, bool) {
	if source != types.FormatOpenAI && source != types.FormatClaude {
		return nil, false
	}
	prefill := strings.TrimRight(partial, " \t\r\n")
	if prefill == "" || constrainedContinuation(body) {
		return nil, false
	}

	continuation, err := cloneJSONMap(body)
	if err != nil {
		return nil, false
	}
	delete(continuation, "tools")
	delete(continuation, "tool_choice")
	delete(continuation, "parallel_tool_calls")
	delete(continuation, "functions")
	delete(continuation, "function_call")
	delete(continuation, "response_format")
	delete(continuation, "output_format")
	delete(continuation, "thinking")
	delete(continuation, "reasoning")
	delete(continuation, "reasoning_effort")
	if outputConfig, ok := continuation["output_config"].(map[string]any); ok {
		delete(outputConfig, "effort")
	}
	if text, ok := continuation["text"].(map[string]any); ok {
		delete(text, "format")
	}
	if !reduceOutputCeiling(continuation, emitted) {
		return nil, false
	}

	messages, ok := continuation["messages"].([]any)
	if !ok {
		return nil, false
	}
	continuation["messages"] = appendContinuationMessage(messages, prefill, strategy)
	continuation["stream"] = true
	return continuation, true
}

func continuationStrategy(route *provider.Route) string {
	if route.Target == types.FormatClaude && supportsAssistantPrefill(route.UpstreamID) {
		return "prefill"
	}
	return "prompt"
}

func supportsAssistantPrefill(model string) bool {
	lower := strings.ToLower(model)
	if strings.Contains(lower, "mythos") {
		return false
	}
	major, minor := claudeVersion(lower)
	if major == 0 {
		return true
	}
	return major < 4 || (major == 4 && minor < 6)
}

func claudeVersion(model string) (int, int) {
	index := strings.Index(model, "claude")
	if index < 0 {
		return 0, 0
	}
	rest := model[index+len("claude"):]
	for i := 0; i < len(rest); i++ {
		if rest[i] < '0' || rest[i] > '9' {
			continue
		}
		major, next := numberAt(rest, i)
		j := next
		if j < len(rest) && (rest[j] == '-' || rest[j] == '.') {
			j++
		}
		if j < len(rest) && rest[j] >= '0' && rest[j] <= '9' {
			minor, after := numberAt(rest, j)
			if after-j <= 2 {
				return major, minor
			}
		}
		return major, 0
	}
	return 0, 0
}

func numberAt(text string, start int) (int, int) {
	value := 0
	index := start
	for index < len(text) && text[index] >= '0' && text[index] <= '9' {
		value = value*10 + int(text[index]-'0')
		index++
	}
	return value, index
}

func constrainedContinuation(body map[string]any) bool {
	if value, ok := numericValue(body["n"]); ok && value > 1 {
		return true
	}
	if format, ok := body["response_format"].(map[string]any); ok {
		if kind, _ := format["type"].(string); kind != "" && kind != "text" {
			return true
		}
	}
	if text, ok := body["text"].(map[string]any); ok {
		if format, ok := text["format"].(map[string]any); ok && format != nil {
			return true
		}
	}
	if format, ok := body["output_format"].(map[string]any); ok && format != nil {
		return true
	}
	if outputConfig, ok := body["output_config"].(map[string]any); ok {
		if format, ok := outputConfig["format"].(map[string]any); ok && format != nil {
			return true
		}
	}
	switch choice := body["tool_choice"].(type) {
	case string:
		if choice == "required" || choice == "any" {
			return true
		}
	case map[string]any:
		if choice != nil {
			return true
		}
	}
	return false
}

func reduceOutputCeiling(body map[string]any, emitted int) bool {
	for _, key := range []string{"max_tokens", "max_completion_tokens", "max_output_tokens"} {
		value, ok := numericValue(body[key])
		if !ok {
			continue
		}
		remaining := value - emitted
		if remaining <= 0 {
			return false
		}
		body[key] = remaining
	}
	return true
}

func appendContinuationMessage(messages []any, partial, strategy string) []any {
	messages = appendAssistantContent(messages, partial)
	if strategy == "prompt" {
		messages = append(messages, map[string]any{"role": "user", "content": continuationInstruction})
	}
	return messages
}

func appendAssistantContent(messages []any, partial string) []any {
	if len(messages) > 0 {
		last, _ := messages[len(messages)-1].(map[string]any)
		if last != nil {
			role, _ := last["role"].(string)
			if role == "assistant" {
				switch content := last["content"].(type) {
				case string:
					last["content"] = content + partial
				case []any:
					last["content"] = append(content, map[string]any{"type": "text", "text": partial})
				default:
					last["content"] = partial
				}
				return messages
			}
		}
	}
	return append(messages, map[string]any{"role": "assistant", "content": partial})
}

func cloneJSONMap(body map[string]any) (map[string]any, error) {
	encoded, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	cloned := map[string]any{}
	if err := json.Unmarshal(encoded, &cloned); err != nil {
		return nil, err
	}
	return cloned, nil
}

func numericValue(value any) (int, bool) {
	switch typed := value.(type) {
	case int:
		return typed, true
	case int64:
		return int(typed), true
	case float64:
		return int(typed), true
	case json.Number:
		parsed, err := typed.Int64()
		return int(parsed), err == nil
	}
	return 0, false
}

func addUsage(left, right tokens.Usage) tokens.Usage {
	return tokens.Usage{
		Prompt:     left.Prompt + right.Prompt,
		Completion: left.Completion + right.Completion,
		Cached:     left.Cached + right.Cached,
		CacheWrite: left.CacheWrite + right.CacheWrite,
		Reasoning:  left.Reasoning + right.Reasoning,
		Total:      left.Total + right.Total,
		Estimated:  left.Estimated || right.Estimated,
	}
}

func (g *Gateway) relayContinuation(w http.ResponseWriter, r *http.Request, upstream io.ReadCloser, route *provider.Route, source types.Format, promptEstimate, baseCompletion int, includeUsage bool, idleTimeout time.Duration, session *streamSession) (tokens.Usage, bool, error) {
	defer upstream.Close()

	var idleFired atomic.Bool
	var idle *time.Timer
	if idleTimeout > 0 {
		idle = time.AfterFunc(idleTimeout, func() {
			idleFired.Store(true)
			upstream.Close()
		})
		defer idle.Stop()
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		return tokens.Usage{}, false, errors.New("streaming unsupported by host")
	}

	accumulator := tokens.NewAccumulator(route.Target)
	state := g.translator.NewState(source)
	reader := bufio.NewReaderSize(upstream, 64*1024)

	session.mu.Lock()
	session.lastWrite = time.Now()
	session.mu.Unlock()

	write := func(fn func() error) error {
		session.mu.Lock()
		defer session.mu.Unlock()
		if err := fn(); err != nil {
			return err
		}
		session.lastWrite = time.Now()
		return nil
	}
	flush := func() {
		session.mu.Lock()
		flusher.Flush()
		session.mu.Unlock()
	}
	writeChunk := func(chunk map[string]any) error {
		return write(func() error {
			if err := writeStreamChunk(w, source, chunk); err != nil {
				return err
			}
			markSentChunk(source, chunk, session)
			return nil
		})
	}
	writeRaw := func(value string) error {
		return write(func() error {
			_, err := io.WriteString(w, value)
			return err
		})
	}

	var wrote bool
	var finishReason string
	var stopReason string
	terminal := false
	blockIndex := session.textBlock
	blockOpen := !session.blockClosed
	streamBytes := 0

	for {
		select {
		case <-r.Context().Done():
			return accumulator.Result(promptEstimate), wrote, r.Context().Err()
		default:
		}

		event, readErr := readSSEEvent(reader, maxStreamBytes-streamBytes)
		if idle != nil && !idleFired.Load() {
			idle.Reset(idleTimeout)
		}
		if readErr != nil {
			if terminal {
				break
			}
			if idleFired.Load() {
				return accumulator.Result(promptEstimate), wrote, errStreamIdle
			}
			if r.Context().Err() != nil {
				return accumulator.Result(promptEstimate), wrote, r.Context().Err()
			}
			if errors.Is(readErr, io.EOF) {
				return accumulator.Result(promptEstimate), wrote, errors.New("continuation stream ended before a finish event")
			}
			return accumulator.Result(promptEstimate), wrote, readErr
		}
		streamBytes += len(event.name) + len(event.data) + 8
		if streamBytes > maxStreamBytes {
			return accumulator.Result(promptEstimate), wrote, errResponseTooLarge
		}
		if event.data == "" {
			continue
		}
		if event.data == "[DONE]" {
			terminal = true
			break
		}

		var chunk map[string]any
		if err := json.Unmarshal([]byte(event.data), &chunk); err != nil {
			continue
		}
		if message, isError := upstreamStreamError(event, chunk); isError {
			return accumulator.Result(promptEstimate), wrote, errors.New(message)
		}

		accumulator.Observe(chunk)
		outputs, err := g.translator.TranslateResponse(route.Target, source, chunk, state)
		if err != nil {
			return accumulator.Result(promptEstimate), wrote, err
		}
		for _, output := range outputs {
			text, safe := continuationChunkText(source, output)
			if !safe {
				session.disqualified = true
				return accumulator.Result(promptEstimate), wrote, errors.New("continuation produced unsupported content")
			}
			if text != "" {
				if source == types.FormatClaude && !blockOpen {
					blockIndex = session.textBlock + 1
					if err := writeChunk(map[string]any{
						"type":          "content_block_start",
						"index":         blockIndex,
						"content_block": map[string]any{"type": "text", "text": ""},
					}); err != nil {
						return accumulator.Result(promptEstimate), wrote, err
					}
					session.mu.Lock()
					session.textBlock = blockIndex
					session.blockClosed = false
					session.mu.Unlock()
					blockOpen = true
				}
				if err := writeChunk(continuationChunk(source, session, text, "", blockIndex)); err != nil {
					return accumulator.Result(promptEstimate), wrote, err
				}
				session.appendPartial(text)
				wrote = true
			}
			if reason := continuationFinishReason(source, output); reason != "" {
				finishReason = reason
				stopReason = reason
				terminal = true
			}
			if source == types.FormatClaude {
				if kind, _ := output["type"].(string); kind == "message_stop" {
					terminal = true
				}
			}
		}
		flush()
		if terminal {
			break
		}
	}

	if !wrote {
		return accumulator.Result(promptEstimate), false, errors.New("continuation produced no content")
	}

	finalUsage := accumulator.Result(promptEstimate)
	finalUsage.Completion = baseCompletion + finalUsage.Completion
	switch source {
	case types.FormatOpenAI:
		if finishReason == "" {
			finishReason = "stop"
		}
		if err := writeChunk(continuationChunk(source, session, "", finishReason, 0)); err != nil {
			return finalUsage, wrote, err
		}
		if includeUsage {
			id := session.originalID
			if id == "" {
				id = "chatcmpl-continuation"
			}
			model := session.originalModel
			if model == "" {
				model = route.UpstreamID
			}
			created := session.originalCreated
			if created == nil {
				created = 0
			}
			if err := writeChunk(map[string]any{
				"id":      id,
				"object":  "chat.completion.chunk",
				"created": created,
				"model":   model,
				"choices": []any{},
				"usage":   tokens.ToOpenAI(finalUsage),
			}); err != nil {
				return finalUsage, wrote, err
			}
		}
		if err := writeRaw("data: [DONE]\n\n"); err != nil {
			return finalUsage, wrote, err
		}
	case types.FormatClaude:
		if blockOpen {
			if err := writeChunk(map[string]any{"type": "content_block_stop", "index": blockIndex}); err != nil {
				return accumulator.Result(promptEstimate), wrote, err
			}
		}
		if stopReason == "" {
			stopReason = "end_turn"
		}
		if err := writeChunk(map[string]any{
			"type":  "message_delta",
			"delta": map[string]any{"stop_reason": stopReason, "stop_sequence": nil},
			"usage": map[string]any{"output_tokens": finalUsage.Completion},
		}); err != nil {
			return finalUsage, wrote, err
		}
		if err := writeChunk(map[string]any{"type": "message_stop"}); err != nil {
			return finalUsage, wrote, err
		}
	}

	flush()
	session.terminalSent = true
	return finalUsage, wrote, nil
}

func continuationChunkText(source types.Format, chunk map[string]any) (string, bool) {
	switch source {
	case types.FormatOpenAI:
		choices, ok := chunk["choices"].([]any)
		if !ok || len(choices) == 0 {
			return "", true
		}
		if len(choices) != 1 {
			return "", false
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			return "", true
		}
		for _, key := range []string{"tool_calls", "function_call", "reasoning_content", "reasoning", "refusal"} {
			if value, exists := delta[key]; exists && meaningfulChunkValue(value) {
				return "", false
			}
		}
		content, exists := delta["content"]
		if !exists || content == nil {
			return "", true
		}
		text, ok := content.(string)
		if !ok {
			return "", false
		}
		return text, true
	case types.FormatClaude:
		kind, _ := chunk["type"].(string)
		switch kind {
		case "content_block_delta":
			delta, _ := chunk["delta"].(map[string]any)
			if deltaType, _ := delta["type"].(string); deltaType == "text_delta" {
				text, _ := delta["text"].(string)
				return text, true
			}
			return "", false
		case "content_block_start":
			block, _ := chunk["content_block"].(map[string]any)
			return "", block == nil || block["type"] == "text"
		case "message_start", "content_block_stop", "message_delta", "message_stop", "ping":
			return "", true
		default:
			return "", false
		}
	}
	return "", false
}

func continuationChunk(source types.Format, session *streamSession, text, finishReason string, index int) map[string]any {
	switch source {
	case types.FormatClaude:
		return map[string]any{
			"type":  "content_block_delta",
			"index": index,
			"delta": map[string]any{"type": "text_delta", "text": text},
		}
	default:
		id := session.originalID
		if id == "" {
			id = "chatcmpl-continuation"
		}
		model := session.originalModel
		if model == "" {
			model = "continued"
		}
		created := session.originalCreated
		if created == nil {
			created = 0
		}
		delta := map[string]any{}
		if text != "" {
			delta["content"] = text
		}
		var finish any
		if finishReason != "" {
			finish = finishReason
		}
		return map[string]any{
			"id":      id,
			"object":  "chat.completion.chunk",
			"created": created,
			"model":   model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		}
	}
}

func continuationFinishReason(source types.Format, chunk map[string]any) string {
	switch source {
	case types.FormatClaude:
		if kind, _ := chunk["type"].(string); kind == "message_delta" {
			delta, _ := chunk["delta"].(map[string]any)
			reason, _ := delta["stop_reason"].(string)
			return reason
		}
	case types.FormatOpenAI:
		choices, _ := chunk["choices"].([]any)
		for _, raw := range choices {
			choice, _ := raw.(map[string]any)
			if reason, _ := choice["finish_reason"].(string); reason != "" {
				return reason
			}
		}
	}
	return ""
}
