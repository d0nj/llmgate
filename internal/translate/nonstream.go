package translate

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func parseToolArguments(value any) any {
	if value == nil || value == "" {
		return map[string]any{}
	}
	if _, ok := value.(string); !ok {
		return value
	}
	return safeParseJSON(value, map[string]any{})
}

func openAICompletionToClaudeMessage(responseBody map[string]any) map[string]any {
	choices := getSlice(responseBody, "choices")
	if len(choices) == 0 {
		return responseBody
	}
	choice := asMap(choices[0])
	message := getMap(choice, "message")
	if message == nil {
		message = map[string]any{}
	}
	content := []any{}

	reasoning := getString(message, "reasoning_content")
	if reasoning == "" {
		reasoning = getString(getMap(message, "provider_specific_fields"), "reasoning_content")
	}
	if reasoning == "" {
		reasoning = getString(message, "reasoning")
	}
	if reasoning != "" {
		content = append(content, map[string]any{"type": ClaudeBlockThinking, "thinking": reasoning})
	}
	if text := getString(message, "content"); text != "" {
		content = append(content, map[string]any{"type": ClaudeBlockText, "text": text})
	}
	for _, raw := range getSlice(message, "tool_calls") {
		toolCall := asMap(raw)
		fn := getMap(toolCall, "function")
		if fn == nil {
			fn = map[string]any{}
		}
		id := getString(toolCall, "id")
		if id == "" {
			id = "toolu_" + intToString(int(nowMillis())) + "_" + intToString(len(content))
		}
		name := getString(fn, "name")
		if name == "" {
			name = getString(toolCall, "name")
		}
		arguments := fn["arguments"]
		if arguments == nil {
			arguments = toolCall["arguments"]
		}
		content = append(content, map[string]any{
			"type":  ClaudeBlockToolUse,
			"id":    id,
			"name":  name,
			"input": parseToolArguments(arguments),
		})
	}
	if len(content) == 0 {
		content = append(content, map[string]any{"type": ClaudeBlockText, "text": ""})
	}

	usage := tokens.FromUsage(types.FormatOpenAI, getMap(responseBody, "usage"))

	id := getString(responseBody, "id")
	if id == "" {
		id = "msg_" + intToString(int(nowMillis()))
	}
	id = strings.TrimPrefix(id, "chatcmpl-")
	model := getString(responseBody, "model")
	if model == "" {
		model = ModelFallback
	}

	return map[string]any{
		"id":            id,
		"type":          ResponsesItemMessage,
		"role":          RoleAssistant,
		"model":         model,
		"content":       content,
		"stop_reason":   fromOpenAIFinish(getString(choice, "finish_reason"), "claude"),
		"stop_sequence": nil,
		"usage":         claudeUsageFromTokens(usage),
	}
}

func openAICompletionToResponses(responseBody map[string]any, customToolNames map[string]bool) map[string]any {
	choices := getSlice(responseBody, "choices")
	if len(choices) == 0 {
		return responseBody
	}
	choice := asMap(choices[0])
	message := getMap(choice, "message")
	if message == nil {
		message = map[string]any{}
	}
	output := []any{}

	reasoning := getString(message, "reasoning_content")
	if reasoning == "" {
		reasoning = getString(message, "reasoning")
	}
	if reasoning != "" {
		output = append(output, map[string]any{
			"type":    ResponsesItemReasoning,
			"summary": []any{map[string]any{"type": ResponsesItemSummaryText, "text": reasoning}},
		})
	}

	if text := getString(message, "content"); text != "" {
		output = append(output, map[string]any{
			"type":    ResponsesItemMessage,
			"role":    RoleAssistant,
			"content": []any{map[string]any{"type": ResponsesItemOutputText, "text": text, "annotations": []any{}}},
		})
	}

	for _, raw := range getSlice(message, "tool_calls") {
		toolCall := asMap(raw)
		fn := getMap(toolCall, "function")
		if fn == nil {
			fn = map[string]any{}
		}
		name := getString(fn, "name")
		custom := customToolNames[name]
		callID := getString(toolCall, "id")
		item := map[string]any{
			"type":    ResponsesItemFunctionCall,
			"id":      "fc_" + callID,
			"call_id": callID,
			"name":    name,
		}
		if custom {
			item["type"] = ResponsesItemCustomToolCall
			item["id"] = "ctc_" + callID
			item["input"] = extractCustomToolInput(fn["arguments"])
		} else {
			if text, ok := fn["arguments"].(string); ok {
				item["arguments"] = text
			} else {
				item["arguments"] = marshalString(defaultIfNil(fn["arguments"], map[string]any{}))
			}
		}
		output = append(output, item)
	}

	usage := tokens.FromUsage(types.FormatOpenAI, getMap(responseBody, "usage"))

	finishReason := getString(choice, "finish_reason")
	status := finishReason
	if status == "" {
		status = "completed"
	}
	id := getString(responseBody, "id")
	id = "resp_" + id
	id = strings.Replace(id, "resp_chatcmpl-", "resp_", 1)
	created := intValue(responseBody, "created")
	if created == 0 {
		created = int(nowSeconds())
	}
	model := getString(responseBody, "model")
	if model == "" {
		model = ModelFallback
	}

	return map[string]any{
		"id":         id,
		"object":     "response",
		"created_at": created,
		"model":      model,
		"status":     status,
		"background": false,
		"error":      nil,
		"output":     output,
		"usage":      responsesUsageFromTokens(usage),
	}
}

var jsonFenceStartRe = regexp.MustCompile(`(?i)^\s*` + "```" + `\s*json\s*\n?`)
var jsonFenceEndRe = regexp.MustCompile(`(?i)\n?\s*` + "```" + `\s*$`)

func claudeBodyToOpenAI(responseBody map[string]any) map[string]any {
	if present(responseBody, "choices") {
		return responseBody
	}
	if content, ok := responseBody["content"]; ok && !isSliceValue(content) {
		return responseBody
	}
	textContent := ""
	thinkingContent := ""
	toolCalls := []any{}
	for _, raw := range getSlice(responseBody, "content") {
		block := asMap(raw)
		switch getString(block, "type") {
		case ClaudeBlockText:
			text := getString(block, "text")
			text = jsonFenceStartRe.ReplaceAllString(text, "")
			text = jsonFenceEndRe.ReplaceAllString(text, "")
			textContent += text
		case ClaudeBlockThinking:
			thinkingContent += getString(block, "thinking")
		case ClaudeBlockToolUse:
			toolCalls = append(toolCalls, map[string]any{
				"id":   block["id"],
				"type": OpenAIBlockFunction,
				"function": map[string]any{
					"name":      block["name"],
					"arguments": marshalString(defaultIfNil(block["input"], map[string]any{})),
				},
			})
		}
	}

	message := map[string]any{"role": RoleAssistant}
	if textContent != "" {
		message["content"] = textContent
	}
	if thinkingContent != "" {
		message["reasoning_content"] = thinkingContent
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
	}
	if textContent == "" && len(toolCalls) == 0 {
		message["content"] = ""
	}

	finishReason := getString(responseBody, "stop_reason")
	if finishReason == "" {
		finishReason = "stop"
	}
	if finishReason == ClaudeStopEndTurn {
		finishReason = OpenAIFinishStop
	}
	if finishReason == ClaudeStopToolUse {
		finishReason = OpenAIFinishToolCalls
	}

	id := getString(responseBody, "id")
	if id == "" {
		id = intToString(int(nowMillis()))
	}
	model := getString(responseBody, "model")
	if model == "" {
		model = "claude"
	}
	result := map[string]any{
		"id":      "chatcmpl-" + id,
		"object":  "chat.completion",
		"created": nowSeconds(),
		"model":   model,
		"choices": []any{map[string]any{
			"index":         0,
			"message":       message,
			"finish_reason": finishReason,
		}},
	}
	if rawUsage := getMap(responseBody, "usage"); rawUsage != nil {
		result["usage"] = tokens.ToOpenAI(tokens.FromUsage(types.FormatClaude, rawUsage))
	}
	return result
}

func geminiResponseCreated(response map[string]any) int64 {
	value := response["createTime"]
	if text, ok := value.(string); ok && text != "" {
		if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
			return parsed.Unix()
		}
		if parsed, err := strconv.ParseFloat(text, 64); err == nil {
			return int64(parsed)
		}
	}
	if number, ok := asFloat(value); ok {
		return int64(number)
	}
	return nowSeconds()
}

func geminiBodyToOpenAI(responseBody map[string]any) map[string]any {
	response := getMap(responseBody, "response")
	if response == nil {
		response = responseBody
	}
	candidates := getSlice(response, "candidates")
	if len(candidates) == 0 {
		return responseBody
	}
	candidate := asMap(candidates[0])
	content := getMap(candidate, "content")
	usage := getMap(response, "usageMetadata")
	if usage == nil {
		usage = getMap(responseBody, "usageMetadata")
	}
	textContent := ""
	reasoningContent := ""
	toolCalls := []any{}

	if content != nil {
		for _, raw := range getSlice(content, "parts") {
			part := asMap(raw)
			if getBool(part, "thought") && getString(part, "text") != "" {
				reasoningContent += getString(part, "text")
			} else if present(part, "text") {
				textContent += getString(part, "text")
			}
			if functionCall := getMap(part, "functionCall"); functionCall != nil {
				name := getString(functionCall, "name")
				toolCalls = append(toolCalls, map[string]any{
					"id":   "call_" + name + "_" + intToString(int(nowMillis())) + "_" + intToString(len(toolCalls)),
					"type": OpenAIBlockFunction,
					"function": map[string]any{
						"name":      name,
						"arguments": marshalString(defaultIfNil(functionCall["args"], map[string]any{})),
					},
				})
			}
			inlineData := getMap(part, "inlineData")
			if inlineData == nil {
				inlineData = getMap(part, "inline_data")
			}
			if data := getString(inlineData, "data"); data != "" {
				mimeType := getString(inlineData, "mimeType")
				if mimeType == "" {
					mimeType = getString(inlineData, "mime_type")
				}
				if mimeType == "" {
					mimeType = DefaultImageMime
				}
				textContent += "\n![image](" + encodeDataURI(mimeType, data) + ")\n"
			}
		}
	}

	message := map[string]any{"role": RoleAssistant}
	if textContent != "" {
		message["content"] = textContent
	}
	if reasoningContent != "" {
		message["reasoning_content"] = reasoningContent
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
	}
	if textContent == "" && len(toolCalls) == 0 {
		message["content"] = ""
	}

	finishReason := strings.ToLower(getString(candidate, "finishReason"))
	if finishReason == "" {
		finishReason = OpenAIFinishStop
	}
	if finishReason == OpenAIFinishStop && len(toolCalls) > 0 {
		finishReason = OpenAIFinishToolCalls
	}

	id := getString(response, "responseId")
	if id == "" {
		id = intToString(int(nowMillis()))
	}
	model := getString(response, "modelVersion")
	if model == "" {
		model = "gemini"
	}
	result := map[string]any{
		"id":      "chatcmpl-" + id,
		"object":  "chat.completion",
		"created": geminiResponseCreated(response),
		"model":   model,
		"choices": []any{map[string]any{
			"index":         0,
			"message":       message,
			"finish_reason": finishReason,
		}},
	}
	if usage != nil {
		result["usage"] = tokens.ToOpenAI(tokens.FromUsage(types.FormatGemini, usage))
	}
	return result
}

func responsesBodyToOpenAI(responseBody map[string]any) map[string]any {
	text := ""
	reasoning := ""
	toolCalls := []any{}
	for _, raw := range getSlice(responseBody, "output") {
		item := asMap(raw)
		switch getString(item, "type") {
		case ResponsesItemReasoning:
			if summary := extractReasoningItemText(item); summary != "" {
				if reasoning != "" {
					reasoning += "\n"
				}
				reasoning += summary
			}
		case ResponsesItemMessage:
			for _, rawPart := range getSlice(item, "content") {
				part := asMap(rawPart)
				if getString(part, "type") == ResponsesItemOutputText {
					text += getString(part, "text")
				}
			}
		case ResponsesItemFunctionCall, ResponsesItemCustomToolCall:
			name := getString(item, "name")
			arguments := getString(item, "arguments")
			if getString(item, "type") == ResponsesItemCustomToolCall {
				arguments = marshalString(map[string]any{"input": defaultIfNil(item["input"], "")})
			}
			toolCalls = append(toolCalls, map[string]any{
				"id":   item["call_id"],
				"type": OpenAIBlockFunction,
				"function": map[string]any{
					"name":      name,
					"arguments": arguments,
				},
			})
		}
	}

	message := map[string]any{"role": RoleAssistant}
	if text != "" {
		message["content"] = text
	}
	if reasoning != "" {
		message["reasoning_content"] = reasoning
	}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
	}
	if text == "" && len(toolCalls) == 0 {
		message["content"] = ""
	}

	finishReason := OpenAIFinishStop
	if len(toolCalls) > 0 {
		finishReason = OpenAIFinishToolCalls
	}
	if getString(responseBody, "status") == "incomplete" && getString(getMap(responseBody, "incomplete_details"), "reason") == "max_output_tokens" {
		finishReason = OpenAIFinishLength
	}

	id := getString(responseBody, "id")
	if id == "" {
		id = intToString(int(nowMillis()))
	}
	id = strings.TrimPrefix(id, "resp_")
	created := intValue(responseBody, "created_at")
	if created == 0 {
		created = int(nowSeconds())
	}
	model := getString(responseBody, "model")
	if model == "" {
		model = ModelFallback
	}
	result := map[string]any{
		"id":      "chatcmpl-" + id,
		"object":  "chat.completion",
		"created": created,
		"model":   model,
		"choices": []any{map[string]any{
			"index":         0,
			"message":       message,
			"finish_reason": finishReason,
		}},
	}
	if rawUsage := getMap(responseBody, "usage"); rawUsage != nil {
		result["usage"] = tokens.ToOpenAI(tokens.FromUsage(types.FormatOpenAIResponses, rawUsage))
	}
	return result
}
