package translate

import (
	"llmgate/internal/types"
)

type requestTranslator func(model string, body map[string]any, stream bool) map[string]any
type responseTranslator func(chunk map[string]any, state *State) []map[string]any

type Translator struct {
	requests  map[string]requestTranslator
	responses map[string]responseTranslator
}

func New() *Translator {
	return &Translator{
		requests: map[string]requestTranslator{
			"openai:claude":           openaiToClaudeRequest,
			"claude:openai":           claudeToOpenAIRequest,
			"openai:gemini":           openaiToGeminiRequest,
			"gemini:openai":           geminiToOpenAIRequest,
			"openai-responses:openai": openaiResponsesToOpenAIRequest,
			"openai:openai-responses": openaiToOpenAIResponsesRequest,
		},
		responses: map[string]responseTranslator{
			"openai:claude":           openaiToClaudeResponse,
			"claude:openai":           claudeToOpenAIResponse,
			"gemini:openai":           geminiToOpenAIResponse,
			"openai:openai-responses": openaiToOpenAIResponsesResponse,
			"openai-responses:openai": openaiResponsesToOpenAIResponse,
		},
	}
}

func routeKey(from, to string) string {
	return from + ":" + to
}

func (t *Translator) NewState(source types.Format) *State {
	return NewState(string(source))
}

func (t *Translator) TranslateRequest(source, target types.Format, model string, body map[string]any, stream bool) (map[string]any, error) {
	src, tgt := string(source), string(target)
	result := cloneMap(body)
	clientLastRole := detectClientLastRole(body)

	if src == tgt {
		if tgt == string(types.FormatOpenAI) {
			ensureToolCallIds(result)
			fixMissingToolResponses(result)
			result = filterToOpenAIFormat(result, false)
		}
		return result, nil
	}

	ensureToolCallIds(result)
	fixMissingToolResponses(result)
	intent := captureThinking(result)

	if direct, ok := t.requests[routeKey(src, tgt)]; ok {
		result = direct(model, result, stream)
	} else {
		if src != string(types.FormatOpenAI) {
			if toOpenAI, ok := t.requests[routeKey(src, "openai")]; ok {
				result = toOpenAI(model, result, stream)
			}
		}
		if tgt != string(types.FormatOpenAI) {
			if fromOpenAI, ok := t.requests[routeKey("openai", tgt)]; ok {
				result = fromOpenAI(model, result, stream)
			}
		}
	}

	applyThinking(tgt, model, result, intent)

	if tgt == string(types.FormatOpenAI) {
		result = filterToOpenAIFormat(result, false)
	}
	if tgt == string(types.FormatClaude) {
		result = prepareClaudeRequest(result)
		if messages, ok := result["messages"].([]any); ok {
			result["messages"] = ensureTrailingUserTurn(messages, clientLastRole)
		}
	}

	return result, nil
}

func (t *Translator) TranslateResponse(target, source types.Format, chunk map[string]any, state *State) ([]map[string]any, error) {
	if state == nil {
		state = NewState(string(source))
	}
	tgt, src := string(target), string(source)
	state.UpstreamFormat = tgt

	if src == tgt {
		if chunk == nil {
			return nil, nil
		}
		if tgt == string(types.FormatOpenAI) {
			ensureStreamToolCallIds(chunk, state.StreamToolCallIDs)
		}
		return []map[string]any{chunk}, nil
	}

	if direct, ok := t.responses[routeKey(tgt, src)]; ok {
		return direct(chunk, state), nil
	}

	results := []map[string]any{}
	if chunk != nil {
		results = []map[string]any{chunk}
	}
	if tgt != string(types.FormatOpenAI) {
		if toOpenAI, ok := t.responses[routeKey(tgt, "openai")]; ok {
			results = []map[string]any{}
			if chunk != nil {
				results = toOpenAI(chunk, state)
			}
		}
	}
	if src != string(types.FormatOpenAI) {
		if fromOpenAI, ok := t.responses[routeKey("openai", src)]; ok {
			final := []map[string]any{}
			for _, intermediate := range results {
				final = append(final, fromOpenAI(intermediate, state)...)
			}
			results = final
		}
	}
	return results, nil
}

func (t *Translator) Flush(target, source types.Format, state *State) ([]map[string]any, error) {
	if state == nil {
		return nil, nil
	}
	tgt, src := string(target), string(source)
	state.UpstreamFormat = tgt

	if tgt == src {
		return nil, nil
	}
	switch routeKey(tgt, src) {
	case "openai:openai-responses":
		return openaiToOpenAIResponsesResponse(nil, state), nil
	case "openai-responses:openai":
		return openaiResponsesToOpenAIResponse(nil, state), nil
	case "openai:claude":
		return flushOpenAIToClaude(state), nil
	case "claude:openai":
		return flushClaudeToOpenAI(state), nil
	case "gemini:openai":
		return flushGeminiToOpenAI(state), nil
	}
	return nil, nil
}

func (t *Translator) TranslateJSON(target, source types.Format, body map[string]any) (map[string]any, error) {
	tgt, src := string(target), string(source)
	result := cloneMap(body)
	if tgt == src {
		return result, nil
	}

	openaiBody := result
	switch tgt {
	case "claude":
		if present(result, "choices") || (present(result, "content") && !isSliceValue(result["content"])) {
			openaiBody = result
		} else {
			openaiBody = claudeBodyToOpenAI(result)
		}
	case "gemini":
		openaiBody = geminiBodyToOpenAI(result)
	case "openai-responses":
		if present(result, "output") {
			openaiBody = responsesBodyToOpenAI(result)
		}
	}

	switch src {
	case "openai":
		return openaiBody, nil
	case "claude":
		return openAICompletionToClaudeMessage(openaiBody), nil
	case "openai-responses":
		return openAICompletionToResponses(openaiBody, nil), nil
	}
	return openaiBody, nil
}

func detectClientLastRole(body map[string]any) string {
	if messages, ok := body["messages"].([]any); ok {
		if len(messages) > 0 {
			return getString(asMap(messages[len(messages)-1]), "role")
		}
	}
	var items []any
	if contents, ok := body["contents"].([]any); ok {
		items = contents
	} else if input, ok := body["input"].([]any); ok {
		items = input
	}
	if items == nil || len(items) == 0 {
		return ""
	}
	role := getString(asMap(items[len(items)-1]), "role")
	if role == RoleAssistant || role == GeminiRoleModel {
		return RoleAssistant
	}
	return ""
}

func isSliceValue(value any) bool {
	_, ok := value.([]any)
	return ok
}
