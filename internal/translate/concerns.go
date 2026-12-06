package translate

import (
	"regexp"
	"strings"

	"llmgate/internal/tokens"
)

func buildChunk(id string, created int64, model string, delta map[string]any, finishReason any) map[string]any {
	return map[string]any{
		"id":      id,
		"object":  "chat.completion.chunk",
		"created": created,
		"model":   model,
		"choices": []any{
			map[string]any{
				"index":         0,
				"delta":         delta,
				"finish_reason": finishReason,
			},
		},
	}
}

func claudeUsageFromTokens(usage tokens.Usage) map[string]any {
	input := usage.Prompt - usage.Cached - usage.CacheWrite
	if input < 0 {
		input = 0
	}
	result := map[string]any{
		"input_tokens":  input,
		"output_tokens": usage.Completion,
	}
	if usage.Cached > 0 {
		result["cache_read_input_tokens"] = usage.Cached
	}
	if usage.CacheWrite > 0 {
		result["cache_creation_input_tokens"] = usage.CacheWrite
	}
	return result
}

func responsesUsageFromTokens(usage tokens.Usage) map[string]any {
	total := usage.Total
	if total <= 0 {
		total = usage.Prompt + usage.Completion
	}
	result := map[string]any{
		"input_tokens":  usage.Prompt,
		"output_tokens": usage.Completion,
		"total_tokens":  total,
	}
	if usage.Cached > 0 {
		result["input_tokens_details"] = map[string]any{"cached_tokens": usage.Cached}
	}
	if usage.Reasoning > 0 {
		result["output_tokens_details"] = map[string]any{"reasoning_tokens": usage.Reasoning}
	}
	return result
}

func toOpenAIFinish(reason string, format string) string {
	switch format {
	case "claude":
		switch reason {
		case ClaudeStopEndTurn:
			return OpenAIFinishStop
		case ClaudeStopMaxTokens:
			return OpenAIFinishLength
		case ClaudeStopToolUse:
			return OpenAIFinishToolCalls
		case ClaudeStopStopSequence:
			return OpenAIFinishStop
		case ClaudeStopRefusal:
			return OpenAIFinishContentFilter
		default:
			return OpenAIFinishStop
		}
	case "gemini":
		switch strings.ToUpper(reason) {
		case GeminiFinishStop:
			return OpenAIFinishStop
		case GeminiFinishMaxTokens:
			return OpenAIFinishLength
		case GeminiFinishSafety, GeminiFinishRecitation, GeminiFinishBlocklist, GeminiFinishProhibitedContent:
			return OpenAIFinishContentFilter
		default:
			return OpenAIFinishStop
		}
	default:
		if reason == "" {
			return OpenAIFinishStop
		}
		return reason
	}
}

func fromOpenAIFinish(reason string, format string) string {
	switch format {
	case "claude":
		switch reason {
		case OpenAIFinishStop:
			return ClaudeStopEndTurn
		case OpenAIFinishLength:
			return ClaudeStopMaxTokens
		case OpenAIFinishToolCalls:
			return ClaudeStopToolUse
		case OpenAIFinishContentFilter:
			return ClaudeStopRefusal
		default:
			return ClaudeStopEndTurn
		}
	default:
		return reason
	}
}

func reasoningDelta(text string) map[string]any {
	return map[string]any{"reasoning_content": text}
}

func extractReasoningText(delta map[string]any) string {
	if delta == nil {
		return ""
	}
	if text, ok := delta["reasoning_content"].(string); ok && text != "" {
		return text
	}
	if text, ok := delta["reasoning"].(string); ok && text != "" {
		return text
	}
	if details, ok := delta["reasoning_details"].([]any); ok {
		var builder strings.Builder
		for _, detail := range details {
			if text, ok := detail.(string); ok {
				builder.WriteString(text)
				continue
			}
			item := asMap(detail)
			if item == nil {
				continue
			}
			if text, ok := item["text"].(string); ok {
				builder.WriteString(text)
				continue
			}
			if text, ok := item["content"].(string); ok {
				builder.WriteString(text)
			}
		}
		return builder.String()
	}
	if content, ok := delta["content"].([]any); ok {
		var builder strings.Builder
		for _, raw := range content {
			part := asMap(raw)
			if part == nil || getString(part, "type") != "thinking" {
				continue
			}
			builder.WriteString(extractTextContent(part["thinking"]))
		}
		return builder.String()
	}
	return ""
}

func encodeDataURI(mimeType, base64Data string) string {
	return "data:" + mimeType + ";base64," + base64Data
}

var dataURIRe = regexp.MustCompile(`(?s)^data:([^;]+);base64,(.+)$`)

func parseDataURI(url any) (string, string, bool) {
	text, ok := url.(string)
	if !ok {
		return "", "", false
	}
	match := dataURIRe.FindStringSubmatch(text)
	if match == nil {
		return "", "", false
	}
	return match[1], match[2], true
}

var anthropicBillingHeaderRe = regexp.MustCompile(`(?i)^x-anthropic-billing-header:[^\n]*(?:\r?\n)?`)

func stripAnthropicBillingHeader(text any) string {
	value, ok := text.(string)
	if !ok {
		return ""
	}
	return anthropicBillingHeaderRe.ReplaceAllString(value, "")
}

func collapseTextParts(parts []any, preserveCacheControl bool) any {
	if len(parts) == 1 {
		block := asMap(parts[0])
		if getString(block, "type") == OpenAIBlockText {
			if !preserveCacheControl || block["cache_control"] == nil {
				return block["text"]
			}
		}
	}
	return parts
}

var toolIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)
var invalidToolIDChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)
var invalidToolNameChars = regexp.MustCompile(`[^a-zA-Z0-9_-]`)

func fallbackToolCallID(index *int) string {
	if index == nil {
		return "call_" + intToString(int(nowMillis()))
	}
	return "call_" + intToString(*index) + "_" + intToString(int(nowMillis()))
}

func generateToolCallID(msgIndex, tcIndex int, toolName string) string {
	name := ""
	if toolName != "" {
		name = "_" + invalidToolNameChars.ReplaceAllString(toolName, "")
	}
	return "call_msg" + intToString(msgIndex) + "_tc" + intToString(tcIndex) + name
}

func sanitizeToolID(id any) string {
	text, ok := id.(string)
	if !ok || text == "" {
		return ""
	}
	return invalidToolIDChars.ReplaceAllString(text, "")
}

func ensureToolCallIds(body map[string]any) map[string]any {
	messages := getSlice(body, "messages")
	if messages == nil {
		return body
	}
	for i, raw := range messages {
		msg := asMap(raw)
		if msg == nil {
			continue
		}
		if getString(msg, "role") == RoleAssistant {
			if toolCalls, ok := msg["tool_calls"].([]any); ok {
				for j, rawCall := range toolCalls {
					call := asMap(rawCall)
					if call == nil {
						continue
					}
					id := getString(call, "id")
					if id == "" || !toolIDPattern.MatchString(id) {
						sanitized := sanitizeToolID(call["id"])
						if sanitized != "" {
							call["id"] = sanitized
						} else {
							call["id"] = generateToolCallID(i, j, getString(getMap(call, "function"), "name"))
						}
					}
					if !present(call, "type") {
						call["type"] = OpenAIBlockFunction
					}
					fn := getMap(call, "function")
					if fn != nil {
						if args, exists := fn["arguments"]; exists {
							if _, isString := args.(string); !isString {
								fn["arguments"] = marshalString(args)
							}
						}
					}
				}
			}
		}
		if getString(msg, "role") == RoleTool {
			if id := getString(msg, "tool_call_id"); id != "" && !toolIDPattern.MatchString(id) {
				sanitized := sanitizeToolID(msg["tool_call_id"])
				if sanitized != "" {
					msg["tool_call_id"] = sanitized
				} else {
					msg["tool_call_id"] = generateToolCallID(i, 0, "")
				}
			}
		}
		if content, ok := msg["content"].([]any); ok {
			for k, rawBlock := range content {
				block := asMap(rawBlock)
				if block == nil {
					continue
				}
				if getString(block, "type") == ClaudeBlockToolUse {
					if id := getString(block, "id"); id != "" && !toolIDPattern.MatchString(id) {
						sanitized := sanitizeToolID(block["id"])
						if sanitized != "" {
							block["id"] = sanitized
						} else {
							block["id"] = generateToolCallID(i, k, getString(block, "name"))
						}
					}
				}
				if getString(block, "type") == ClaudeBlockToolResult {
					if id := getString(block, "tool_use_id"); id != "" && !toolIDPattern.MatchString(id) {
						sanitized := sanitizeToolID(block["tool_use_id"])
						if sanitized != "" {
							block["tool_use_id"] = sanitized
						} else {
							block["tool_use_id"] = generateToolCallID(i, k, "")
						}
					}
				}
			}
		}
	}
	return body
}

func toolCallIDs(msg map[string]any) []string {
	if getString(msg, "role") != RoleAssistant {
		return nil
	}
	ids := []string{}
	if toolCalls, ok := msg["tool_calls"].([]any); ok {
		for _, raw := range toolCalls {
			if id := getString(asMap(raw), "id"); id != "" {
				ids = append(ids, id)
			}
		}
	}
	if content, ok := msg["content"].([]any); ok {
		for _, raw := range content {
			block := asMap(raw)
			if getString(block, "type") == ClaudeBlockToolUse {
				if id := getString(block, "id"); id != "" {
					ids = append(ids, id)
				}
			}
		}
	}
	return ids
}

func hasToolResults(msg map[string]any, ids []string) bool {
	if msg == nil || len(ids) == 0 {
		return false
	}
	if getString(msg, "role") == RoleTool {
		id := getString(msg, "tool_call_id")
		for _, candidate := range ids {
			if candidate == id {
				return true
			}
		}
		return false
	}
	if getString(msg, "role") == RoleUser {
		if content, ok := msg["content"].([]any); ok {
			for _, raw := range content {
				block := asMap(raw)
				if getString(block, "type") != ClaudeBlockToolResult {
					continue
				}
				id := getString(block, "tool_use_id")
				for _, candidate := range ids {
					if candidate == id {
						return true
					}
				}
			}
		}
	}
	return false
}

func fixMissingToolResponses(body map[string]any) map[string]any {
	messages := getSlice(body, "messages")
	if messages == nil {
		return body
	}
	result := make([]any, 0, len(messages))
	for i, raw := range messages {
		msg := asMap(raw)
		result = append(result, raw)
		ids := toolCallIDs(msg)
		if len(ids) == 0 {
			continue
		}
		var next map[string]any
		if i+1 < len(messages) {
			next = asMap(messages[i+1])
		}
		if next != nil && hasToolResults(next, ids) {
			continue
		}
		for _, id := range ids {
			result = append(result, map[string]any{
				"role":         RoleTool,
				"tool_call_id": id,
				"content":      "",
			})
		}
	}
	body["messages"] = result
	return body
}

func ensureStreamToolCallIds(chunk map[string]any, seenIDs map[int]string) bool {
	choices := getSlice(chunk, "choices")
	if len(choices) == 0 {
		return false
	}
	changed := false
	for _, rawChoice := range choices {
		choice := asMap(rawChoice)
		delta := getMap(choice, "delta")
		calls := getSlice(delta, "tool_calls")
		if calls == nil {
			continue
		}
		for _, rawCall := range calls {
			call := asMap(rawCall)
			if call == nil {
				continue
			}
			id := getString(call, "id")
			if id != "" {
				if index, ok := getInt(call, "index"); ok {
					seenIDs[index] = id
				}
				continue
			}
			index, hasIndex := getInt(call, "index")
			known := ""
			if hasIndex {
				known = seenIDs[index]
			}
			if known == "" {
				if hasIndex {
					i := index
					known = fallbackToolCallID(&i)
				} else {
					known = fallbackToolCallID(nil)
				}
			}
			call["id"] = known
			if hasIndex {
				seenIDs[index] = known
			}
			changed = true
		}
	}
	return changed
}
