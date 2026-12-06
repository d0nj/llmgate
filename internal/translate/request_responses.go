package translate

import (
	"encoding/json"
	"strings"
	"sync/atomic"
)

const maxToolNameLen = 128
const maxResponsesCallIDLen = 64

var responsesCallIDSeq int64

func nextResponsesCallID() string {
	value := atomic.AddInt64(&responsesCallIDSeq, 1)
	return "call_" + intToString(int(nowMillis())) + "_" + intToString(int(value))
}

func clampResponsesCallID(id any) string {
	text, ok := id.(string)
	if !ok || text == "" {
		return nextResponsesCallID()
	}
	if len(text) > maxResponsesCallIDLen {
		return text[:maxResponsesCallIDLen]
	}
	return text
}

func coerceResponsesArguments(value any) string {
	if value == nil || value == "" {
		return "{}"
	}
	if text, ok := value.(string); ok {
		var parsed any
		if err := json.Unmarshal([]byte(text), &parsed); err != nil {
			return "{}"
		}
		return text
	}
	return marshalString(value)
}

func coerceResponsesOutput(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	if value == nil {
		return ""
	}
	if items, ok := value.([]any); ok {
		var builder strings.Builder
		for _, raw := range items {
			item := asMap(raw)
			if item != nil {
				if text, ok := item["text"].(string); ok {
					builder.WriteString(text)
					continue
				}
			}
			builder.WriteString(marshalString(raw))
		}
		return builder.String()
	}
	return marshalString(value)
}

func normalizeResponsesInput(input any) []any {
	if text, ok := input.(string); ok {
		if strings.TrimSpace(text) == "" {
			text = "..."
		}
		return []any{map[string]any{
			"type":    ResponsesItemMessage,
			"role":    RoleUser,
			"content": []any{map[string]any{"type": ResponsesItemInputText, "text": text}},
		}}
	}
	if items, ok := input.([]any); ok {
		if len(items) == 0 {
			return []any{map[string]any{
				"type":    ResponsesItemMessage,
				"role":    RoleUser,
				"content": []any{map[string]any{"type": ResponsesItemInputText, "text": "..."}},
			}}
		}
		return items
	}
	return nil
}

func responsesItemType(item map[string]any) string {
	if itemType := getString(item, "type"); itemType != "" {
		return itemType
	}
	if getString(item, "role") != "" {
		return ResponsesItemMessage
	}
	return ""
}

func extractReasoningItemText(item map[string]any) string {
	texts := []string{}
	if summary, ok := item["summary"].([]any); ok {
		for _, raw := range summary {
			if text, ok := asMap(raw)["text"].(string); ok && text != "" {
				texts = append(texts, text)
			}
		}
		if len(texts) > 0 {
			return joinStrings(texts, "\n")
		}
	}
	if content, ok := item["content"].([]any); ok {
		for _, raw := range content {
			if text, ok := asMap(raw)["text"].(string); ok && text != "" {
				texts = append(texts, text)
			}
		}
		if len(texts) > 0 {
			return joinStrings(texts, "\n")
		}
	}
	return ""
}

func openaiResponsesToOpenAIRequest(model string, body map[string]any, stream bool) map[string]any {
	if !present(body, "input") {
		return body
	}
	result := cloneMap(body)
	result["messages"] = []any{}

	if instructions := getString(body, "instructions"); instructions != "" {
		messages := getSlice(result, "messages")
		result["messages"] = append(messages, map[string]any{"role": RoleSystem, "content": instructions})
	}

	var currentAssistant map[string]any
	pendingToolResults := []any{}
	pendingReasoning := ""
	pendingReasoningEncrypted := ""
	additionalTools := []any{}
	customToolNames := []string{}
	customSeen := map[string]bool{}

	inputItems := normalizeResponsesInput(body["input"])
	if inputItems == nil {
		return body
	}

	attachPendingReasoning := func(msg map[string]any) {
		if pendingReasoning != "" {
			msg["reasoning_content"] = pendingReasoning
		}
		if pendingReasoningEncrypted != "" {
			msg["encrypted_content"] = pendingReasoningEncrypted
		}
		pendingReasoning = ""
		pendingReasoningEncrypted = ""
	}

	flushAssistant := func() {
		if currentAssistant != nil {
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, currentAssistant)
			currentAssistant = nil
		}
	}

	flushToolResults := func() {
		if len(pendingToolResults) > 0 {
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, pendingToolResults...)
			pendingToolResults = []any{}
		}
	}

	for _, raw := range inputItems {
		item := asMap(raw)
		if item == nil {
			continue
		}
		switch responsesItemType(item) {
		case ResponsesItemMessage:
			flushAssistant()
			flushToolResults()
			var content any
			if items, ok := item["content"].([]any); ok {
				converted := make([]any, 0, len(items))
				for _, rawPart := range items {
					part := asMap(rawPart)
					switch getString(part, "type") {
					case ResponsesItemInputText, ResponsesItemOutputText:
						converted = append(converted, map[string]any{"type": OpenAIBlockText, "text": part["text"]})
					case ResponsesItemInputImage:
						url := getString(part, "image_url")
						if url == "" {
							url = getString(part, "file_id")
						}
						detail := getString(part, "detail")
						if detail == "" {
							detail = "auto"
						}
						converted = append(converted, map[string]any{
							"type":      OpenAIBlockImageURL,
							"image_url": map[string]any{"url": url, "detail": detail},
						})
					default:
						converted = append(converted, part)
					}
				}
				content = converted
			} else {
				content = item["content"]
			}
			msg := map[string]any{"role": item["role"], "content": content}
			if getString(item, "role") == RoleAssistant {
				attachPendingReasoning(msg)
			} else {
				pendingReasoning = ""
				pendingReasoningEncrypted = ""
			}
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, msg)

		case ResponsesItemFunctionCall, ResponsesItemCustomToolCall:
			if currentAssistant == nil {
				currentAssistant = map[string]any{"role": RoleAssistant, "content": nil, "tool_calls": []any{}}
				attachPendingReasoning(currentAssistant)
			}
			name := getString(item, "name")
			if name == "" || strings.TrimSpace(name) == "" {
				continue
			}
			itemType := responsesItemType(item)
			if itemType == ResponsesItemCustomToolCall {
				if !customSeen[name] {
					customSeen[name] = true
					customToolNames = append(customToolNames, name)
				}
			}
			var toolInput any
			if itemType == ResponsesItemCustomToolCall {
				if text, ok := item["input"].(string); ok {
					toolInput = map[string]any{"input": text}
				} else {
					toolInput = map[string]any{"input": marshalString(defaultIfNil(item["input"], ""))}
				}
			} else {
				toolInput = item["arguments"]
			}
			arguments := ""
			if text, ok := toolInput.(string); ok {
				arguments = text
			} else {
				arguments = marshalString(defaultIfNil(toolInput, map[string]any{}))
			}
			calls := getSlice(currentAssistant, "tool_calls")
			currentAssistant["tool_calls"] = append(calls, map[string]any{
				"id":   item["call_id"],
				"type": OpenAIBlockFunction,
				"function": map[string]any{
					"name":      name,
					"arguments": arguments,
				},
			})

		case ResponsesItemFunctionCallOut, ResponsesItemCustomToolCallOut:
			flushAssistant()
			flushToolResults()
			output := ""
			if text, ok := item["output"].(string); ok {
				output = text
			} else {
				output = marshalString(item["output"])
			}
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, map[string]any{
				"role":         RoleTool,
				"tool_call_id": item["call_id"],
				"content":      output,
			})

		case ResponsesItemAdditionalTools:
			if tools, ok := item["tools"].([]any); ok {
				additionalTools = append(additionalTools, tools...)
			}

		case ResponsesItemReasoning:
			text := extractReasoningItemText(item)
			if text != "" {
				if pendingReasoning != "" {
					pendingReasoning += "\n"
				}
				pendingReasoning += text
			}
			if encrypted, ok := item["encrypted_content"].(string); ok && encrypted != "" {
				pendingReasoningEncrypted = encrypted
			}
			continue
		}
	}

	flushAssistant()
	flushToolResults()

	responseTools := []any{}
	if tools, ok := body["tools"].([]any); ok {
		responseTools = append(responseTools, tools...)
	}
	responseTools = append(responseTools, additionalTools...)
	if len(responseTools) > 0 {
		converted := []any{}
		for _, raw := range responseTools {
			tool := asMap(raw)
			if tool == nil {
				continue
			}
			if present(tool, "function") {
				converted = append(converted, tool)
				continue
			}
			name := getString(tool, "name")
			if name == "" || strings.TrimSpace(name) == "" {
				continue
			}
			if getString(tool, "type") == "custom" {
				if !customSeen[name] {
					customSeen[name] = true
					customToolNames = append(customToolNames, name)
				}
				formatHint := ""
				if format := getMap(tool, "format"); format != nil {
					hints := []string{}
					if syntax := getString(format, "syntax"); syntax != "" {
						hints = append(hints, syntax)
					}
					if definition := getString(format, "definition"); definition != "" {
						hints = append(hints, definition)
					}
					formatHint = joinStrings(hints, "\n")
				}
				description := getString(tool, "description")
				if formatHint != "" {
					if description != "" {
						description += "\n\n"
					}
					description += formatHint
				}
				converted = append(converted, map[string]any{
					"type": OpenAIBlockFunction,
					"function": map[string]any{
						"name":        name,
						"description": description,
						"parameters": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"input": map[string]any{
									"type":        "string",
									"description": "Raw freeform input for this custom tool",
								},
							},
							"required":             []any{"input"},
							"additionalProperties": false,
						},
					},
				})
				continue
			}
			fn := map[string]any{
				"name":        name,
				"description": getString(tool, "description"),
				"parameters":  normalizeToolParameters(tool["parameters"]),
			}
			if present(tool, "strict") {
				fn["strict"] = tool["strict"]
			}
			converted = append(converted, map[string]any{"type": OpenAIBlockFunction, "function": fn})
		}
		result["tools"] = converted
	}
	if len(customToolNames) > 0 {
		names := make([]any, len(customToolNames))
		for i, name := range customToolNames {
			names[i] = name
		}
		result["_customToolNames"] = names
	}

	if present(result, "max_output_tokens") {
		if !present(result, "max_tokens") {
			result["max_tokens"] = result["max_output_tokens"]
		}
		delete(result, "max_output_tokens")
	}

	if choice := chatToolChoiceFromResponses(result["tool_choice"]); choice != nil {
		result["tool_choice"] = choice
	} else {
		delete(result, "tool_choice")
	}
	if format := chatResponseFormatFromResponses(result["text"]); format != nil {
		result["response_format"] = format
	}

	delete(result, "input")
	delete(result, "instructions")
	delete(result, "include")
	delete(result, "store")
	delete(result, "text")
	delete(result, "truncation")
	delete(result, "previous_response_id")
	delete(result, "background")
	delete(result, "max_tool_calls")
	delete(result, "conversation")
	if effort := getString(getMap(result, "reasoning"), "effort"); effort != "" {
		result["reasoning_effort"] = effort
	}
	delete(result, "reasoning")
	delete(result, "client_metadata")

	return result
}

func extractInstructionsText(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	if items, ok := content.([]any); ok {
		texts := []string{}
		for _, raw := range items {
			item := asMap(raw)
			if text, ok := item["text"].(string); ok && text != "" {
				texts = append(texts, text)
				continue
			}
			if text, ok := item["content"].(string); ok && text != "" {
				texts = append(texts, text)
			}
		}
		return joinStrings(texts, "\n")
	}
	return ""
}

func normalizeToolParameters(params any) any {
	if params == nil {
		return map[string]any{"type": "object", "properties": map[string]any{}}
	}
	object, ok := params.(map[string]any)
	if !ok {
		return params
	}
	if getString(object, "type") == "object" && !present(object, "properties") {
		copied := cloneMap(object)
		copied["properties"] = map[string]any{}
		return copied
	}
	return object
}

func buildReasoningInputItem(msg map[string]any) map[string]any {
	if msg == nil {
		return nil
	}
	encrypted := ""
	if text, ok := msg["encrypted_content"].(string); ok && text != "" {
		encrypted = text
	} else if text, ok := msg["reasoning_encrypted_content"].(string); ok && text != "" {
		encrypted = text
	} else if text, ok := getMap(msg, "reasoning")["encrypted_content"].(string); ok && text != "" {
		encrypted = text
	}

	summaryText := ""
	if text, ok := msg["reasoning_content"].(string); ok && strings.TrimSpace(text) != "" {
		summaryText = text
	} else if text, ok := msg["reasoning"].(string); ok && strings.TrimSpace(text) != "" {
		summaryText = text
	} else if details, ok := msg["reasoning_details"].([]any); ok {
		texts := []string{}
		for _, raw := range details {
			detail := asMap(raw)
			if text, ok := detail["text"].(string); ok && text != "" {
				texts = append(texts, text)
				continue
			}
			if text, ok := detail["content"].(string); ok && text != "" {
				texts = append(texts, text)
			}
		}
		summaryText = joinStrings(texts, "\n")
	}

	if encrypted == "" && summaryText == "" {
		return nil
	}
	item := map[string]any{"type": ResponsesItemReasoning}
	if summaryText != "" {
		item["summary"] = []any{map[string]any{"type": ResponsesItemSummaryText, "text": summaryText}}
	}
	if encrypted != "" {
		item["encrypted_content"] = encrypted
	}
	return item
}

func openaiToOpenAIResponsesRequest(model string, body map[string]any, stream bool) map[string]any {
	if present(body, "input") {
		out := cloneMap(body)
		out["model"] = model
		out["stream"] = true
		if !present(out, "max_output_tokens") {
			if present(out, "max_completion_tokens") {
				out["max_output_tokens"] = out["max_completion_tokens"]
			} else if present(out, "max_tokens") {
				out["max_output_tokens"] = out["max_tokens"]
			}
		}
		delete(out, "max_tokens")
		delete(out, "max_completion_tokens")
		return out
	}

	result := map[string]any{
		"model":  model,
		"input":  []any{},
		"stream": true,
		"store":  false,
	}

	hasSystemMessage := false
	messages := getSlice(body, "messages")
	for _, raw := range messages {
		msg := asMap(raw)
		if msg == nil {
			continue
		}
		role := getString(msg, "role")
		if role == RoleSystem || role == RoleDeveloper {
			if !hasSystemMessage {
				result["instructions"] = extractInstructionsText(msg["content"])
				hasSystemMessage = true
			}
			continue
		}

		if role == RoleUser || role == RoleAssistant {
			if role == RoleAssistant {
				if item := buildReasoningInputItem(msg); item != nil {
					input := getSlice(result, "input")
					result["input"] = append(input, item)
				}
			}
			contentType := ResponsesItemOutputText
			if role == RoleUser {
				contentType = ResponsesItemInputText
			}
			content := []any{}
			if text, ok := msg["content"].(string); ok {
				content = append(content, map[string]any{"type": contentType, "text": text})
			} else if items, ok := msg["content"].([]any); ok {
				for _, rawPart := range items {
					part := asMap(rawPart)
					switch getString(part, "type") {
					case OpenAIBlockText:
						content = append(content, map[string]any{"type": contentType, "text": part["text"]})
					case OpenAIBlockImageURL:
						url := ""
						detail := "auto"
						if text, ok := part["image_url"].(string); ok {
							url = text
						} else if image := getMap(part, "image_url"); image != nil {
							url = getString(image, "url")
							if value := getString(image, "detail"); value != "" {
								detail = value
							}
						}
						content = append(content, map[string]any{"type": ResponsesItemInputImage, "image_url": url, "detail": detail})
					case ResponsesItemInputImage:
						content = append(content, part)
					default:
						text := part["text"]
						if text == nil {
							text = part["content"]
						}
						if text == nil {
							text = marshalString(part)
						}
						textValue := ""
						if value, ok := text.(string); ok {
							textValue = value
						} else {
							textValue = marshalString(text)
						}
						content = append(content, map[string]any{"type": contentType, "text": textValue})
					}
				}
			}
			if len(content) > 0 {
				input := getSlice(result, "input")
				result["input"] = append(input, map[string]any{
					"type":    ResponsesItemMessage,
					"role":    role,
					"content": content,
				})
			}
		}

		if role == RoleAssistant {
			for _, rawCall := range getSlice(msg, "tool_calls") {
				call := asMap(rawCall)
				name := strings.TrimSpace(getString(getMap(call, "function"), "name"))
				if name == "" {
					continue
				}
				if len(name) > maxToolNameLen {
					name = name[:maxToolNameLen]
				}
				input := getSlice(result, "input")
				result["input"] = append(input, map[string]any{
					"type":      ResponsesItemFunctionCall,
					"call_id":   clampResponsesCallID(call["id"]),
					"name":      name,
					"arguments": coerceResponsesArguments(getMap(call, "function")["arguments"]),
				})
			}
		}

		if role == RoleTool {
			input := getSlice(result, "input")
			result["input"] = append(input, map[string]any{
				"type":    ResponsesItemFunctionCallOut,
				"call_id": clampResponsesCallID(msg["tool_call_id"]),
				"output":  coerceResponsesOutput(msg["content"]),
			})
		}
	}

	if !hasSystemMessage {
		result["instructions"] = ""
	}

	if tools, ok := body["tools"].([]any); ok {
		converted := []any{}
		for _, raw := range tools {
			tool := asMap(raw)
			if getString(tool, "type") == OpenAIBlockFunction {
				name := strings.TrimSpace(getString(getMap(tool, "function"), "name"))
				if name == "" {
					continue
				}
				if len(name) > maxToolNameLen {
					name = name[:maxToolNameLen]
				}
				fn := map[string]any{
					"type":        OpenAIBlockFunction,
					"name":        name,
					"description": getString(getMap(tool, "function"), "description"),
					"parameters":  normalizeToolParameters(getMap(tool, "function")["parameters"]),
				}
				if present(getMap(tool, "function"), "strict") {
					fn["strict"] = getMap(tool, "function")["strict"]
				}
				converted = append(converted, fn)
				continue
			}
			converted = append(converted, tool)
		}
		result["tools"] = converted
	}

	if present(body, "temperature") {
		result["temperature"] = body["temperature"]
	}
	if present(body, "max_output_tokens") {
		result["max_output_tokens"] = body["max_output_tokens"]
	} else if present(body, "max_completion_tokens") {
		result["max_output_tokens"] = body["max_completion_tokens"]
	} else if present(body, "max_tokens") {
		result["max_output_tokens"] = body["max_tokens"]
	}
	if present(body, "top_p") {
		result["top_p"] = body["top_p"]
	}
	if choice := responsesToolChoice(body["tool_choice"]); choice != nil {
		result["tool_choice"] = choice
	}
	if parallel, ok := body["parallel_tool_calls"].(bool); ok {
		result["parallel_tool_calls"] = parallel
	}
	if format := responsesTextFormat(body["response_format"]); format != nil {
		text := getMap(result, "text")
		if text == nil {
			text = map[string]any{}
		}
		text["format"] = format
		result["text"] = text
	}
	if verbosity := getString(body, "verbosity"); verbosity != "" {
		text := getMap(result, "text")
		if text == nil {
			text = map[string]any{}
		}
		text["verbosity"] = verbosity
		result["text"] = text
	}
	for _, key := range []string{"metadata", "stream_options", "truncation", "include", "store", "background", "max_tool_calls", "safety_identifier"} {
		if present(body, key) {
			result[key] = body[key]
		}
	}
	if user, ok := body["user"].(string); ok && user != "" {
		if len(user) > 64 {
			user = user[:64]
		}
		result["user"] = user
	}
	if present(body, "reasoning") {
		result["reasoning"] = body["reasoning"]
	}
	if effort := getString(body, "reasoning_effort"); effort != "" {
		result["reasoning"] = map[string]any{"effort": effort, "summary": "auto"}
	}
	if present(body, "service_tier") {
		result["service_tier"] = body["service_tier"]
	}
	if present(body, "prompt_cache_key") {
		result["prompt_cache_key"] = body["prompt_cache_key"]
	}

	return result
}
