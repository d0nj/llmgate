package translate

import (
	"regexp"
	"strings"
)

var geminiFunctionNameChars = regexp.MustCompile(`[^a-zA-Z0-9_.:\-]`)
var geminiFunctionNameStart = regexp.MustCompile(`^[a-zA-Z_]`)

func sanitizeGeminiFunctionName(name string) string {
	if name == "" {
		return "_unknown"
	}
	sanitized := geminiFunctionNameChars.ReplaceAllString(name, "_")
	if !geminiFunctionNameStart.MatchString(sanitized) {
		sanitized = "_" + sanitized
	}
	if len(sanitized) > 64 {
		sanitized = sanitized[:64]
	}
	return sanitized
}

func isGemini4Model(model string) bool {
	lower := strings.ToLower(model)
	return strings.Contains(lower, "gemini-4") || strings.Contains(lower, "gemini4")
}

type toolCallIDUniquifier struct {
	used map[string]bool
}

func newToolCallIDUniquifier() *toolCallIDUniquifier {
	return &toolCallIDUniquifier{used: map[string]bool{}}
}

func (u *toolCallIDUniquifier) Next(id string) string {
	if id == "" {
		return id
	}
	if !u.used[id] {
		u.used[id] = true
		return id
	}
	n := 2
	candidate := id + "-" + intToString(n)
	for u.used[candidate] {
		n++
		candidate = id + "-" + intToString(n)
	}
	u.used[candidate] = true
	return candidate
}

func cloneSafetySettings() []any {
	out := make([]any, 0, len(defaultSafetySettings))
	for _, raw := range defaultSafetySettings {
		out = append(out, cloneMap(asMap(raw)))
	}
	return out
}

func openaiToGeminiRequest(model string, body map[string]any, stream bool) map[string]any {
	result := map[string]any{
		"model":            model,
		"contents":         []any{},
		"generationConfig": map[string]any{},
		"safetySettings":   cloneSafetySettings(),
	}
	generationConfig := getMap(result, "generationConfig")
	allowSampling := !isGemini4Model(model)
	if allowSampling && present(body, "temperature") {
		generationConfig["temperature"] = body["temperature"]
	}
	if allowSampling && present(body, "top_p") {
		generationConfig["topP"] = body["top_p"]
	}
	if allowSampling && present(body, "top_k") {
		generationConfig["topK"] = body["top_k"]
	}
	if present(body, "max_completion_tokens") {
		generationConfig["maxOutputTokens"] = body["max_completion_tokens"]
	} else if present(body, "max_tokens") {
		generationConfig["maxOutputTokens"] = body["max_tokens"]
	}
	if stop := stopSequenceList(body["stop"], 5); len(stop) > 0 {
		generationConfig["stopSequences"] = stop
	}
	if present(body, "seed") {
		generationConfig["seed"] = body["seed"]
	}
	if count, ok := asFloat(body["n"]); ok && count >= 1 {
		generationConfig["candidateCount"] = int(count)
	}
	if allowSampling && present(body, "presence_penalty") {
		generationConfig["presencePenalty"] = body["presence_penalty"]
	}
	if allowSampling && present(body, "frequency_penalty") {
		generationConfig["frequencyPenalty"] = body["frequency_penalty"]
	}
	if present(body, "response_format") {
		applyGeminiResponseFormat(generationConfig, body["response_format"])
	}

	messages := getSlice(body, "messages")
	tcID2Name := map[string]string{}
	for _, raw := range messages {
		msg := asMap(raw)
		if getString(msg, "role") != RoleAssistant {
			continue
		}
		for _, rawCall := range getSlice(msg, "tool_calls") {
			call := asMap(rawCall)
			name := getString(getMap(call, "function"), "name")
			if getString(call, "type") == OpenAIBlockFunction && getString(call, "id") != "" && name != "" {
				tcID2Name[getString(call, "id")] = name
			}
		}
	}

	toolResponses := map[string][]string{}
	for _, raw := range messages {
		msg := asMap(raw)
		if getString(msg, "role") == RoleTool && getString(msg, "tool_call_id") != "" {
			id := getString(msg, "tool_call_id")
			toolResponses[id] = append(toolResponses[id], getString(msg, "content"))
		}
	}
	toolResponseCursor := map[string]int{}
	uniquifier := newToolCallIDUniquifier()

	contents := []any{}
	if len(messages) > 1 {
		for _, raw := range messages {
			msg := asMap(raw)
			role := getString(msg, "role")
			if role != RoleSystem && role != RoleDeveloper {
				continue
			}
			text := getString(msg, "content")
			if _, ok := msg["content"].(string); !ok {
				text = extractTextContent(msg["content"])
			}
			result["systemInstruction"] = map[string]any{
				"role":  GeminiRoleUser,
				"parts": []any{map[string]any{"text": text}},
			}
		}
	}

	for i, raw := range messages {
		msg := asMap(raw)
		role := getString(msg, "role")
		content := msg["content"]
		switch {
		case (role == RoleSystem || role == RoleDeveloper) && len(messages) > 1:
			continue
		case role == RoleUser || ((role == RoleSystem || role == RoleDeveloper) && len(messages) == 1):
			parts := convertOpenAIContentToParts(content)
			if len(parts) > 0 {
				contents = append(contents, map[string]any{"role": GeminiRoleUser, "parts": parts})
			}
		case role == RoleAssistant:
			parts := []any{}
			if reasoning, ok := msg["reasoning_content"].(string); ok && reasoning != "" {
				parts = append(parts,
					map[string]any{"thought": true, "text": reasoning},
					map[string]any{"thoughtSignature": DefaultThinkingAGSignature, "text": ""},
				)
			}
			if content != nil {
				text := ""
				if value, ok := content.(string); ok {
					text = value
				} else {
					text = extractTextContent(content)
				}
				if text != "" {
					parts = append(parts, map[string]any{"text": text})
				}
			}
			toolCalls := getSlice(msg, "tool_calls")
			if toolCalls != nil {
				type callPair struct {
					origID string
					emitID string
					name   string
				}
				pairs := []callPair{}
				firstFunctionCallSeen := false
				for _, rawCall := range toolCalls {
					call := asMap(rawCall)
					if getString(call, "type") != OpenAIBlockFunction {
						continue
					}
					fn := getMap(call, "function")
					args := tryParseJSON(defaultString(fn["arguments"], "{}"))
					callSignature := ""
					if !firstFunctionCallSeen {
						callSignature = DefaultThinkingAGSignature
					}
					firstFunctionCallSeen = true
					emitID := uniquifier.Next(getString(call, "id"))
					part := map[string]any{
						"functionCall": map[string]any{
							"id":   emitID,
							"name": sanitizeGeminiFunctionName(getString(fn, "name")),
							"args": args,
						},
					}
					if callSignature != "" {
						part["thoughtSignature"] = callSignature
					}
					parts = append(parts, part)
					pairs = append(pairs, callPair{origID: getString(call, "id"), emitID: emitID, name: getString(fn, "name")})
				}

				if len(parts) > 0 {
					contents = append(contents, map[string]any{"role": GeminiRoleModel, "parts": parts})
				}

				isIntermediate := i < len(messages)-1
				hasActualResponses := false
				for _, pair := range pairs {
					if toolResponseCursor[pair.origID] < len(toolResponses[pair.origID]) {
						hasActualResponses = true
						break
					}
				}
				if hasActualResponses || isIntermediate {
					toolParts := []any{}
					for _, pair := range pairs {
						queue := toolResponses[pair.origID]
						cursor := toolResponseCursor[pair.origID]
						resp := ""
						if cursor < len(queue) {
							resp = queue[cursor]
							toolResponseCursor[pair.origID] = cursor + 1
						}
						name := pair.name
						if name == "" {
							name = tcID2Name[pair.origID]
						}
						if name == "" {
							idParts := strings.Split(pair.origID, "-")
							if len(idParts) > 2 {
								name = strings.Join(idParts[:len(idParts)-2], "-")
							} else {
								name = pair.origID
							}
						}
						parsedResp := tryParseJSON(resp)
						if parsedResp == nil {
							parsedResp = map[string]any{"result": resp}
						} else if _, isMap := parsedResp.(map[string]any); !isMap {
							if _, isSlice := parsedResp.([]any); !isSlice {
								parsedResp = map[string]any{"result": parsedResp}
							}
						}
						toolParts = append(toolParts, map[string]any{
							"functionResponse": map[string]any{
								"id":       pair.emitID,
								"name":     sanitizeGeminiFunctionName(name),
								"response": map[string]any{"result": parsedResp},
							},
						})
					}
					if len(toolParts) > 0 {
						contents = append(contents, map[string]any{"role": GeminiRoleUser, "parts": toolParts})
					}
				}
			} else if len(parts) > 0 {
				contents = append(contents, map[string]any{"role": GeminiRoleModel, "parts": parts})
			}
		}
	}

	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		declarations := []any{}
		for _, raw := range tools {
			tool := asMap(raw)
			if tool == nil {
				continue
			}
			if name := getString(tool, "name"); name != "" && present(tool, "input_schema") {
				declarations = append(declarations, map[string]any{
					"name":        sanitizeGeminiFunctionName(name),
					"description": getString(tool, "description"),
					"parameters":  cloneValue(defaultIfNil(tool["input_schema"], map[string]any{"type": "object", "properties": map[string]any{}})),
				})
				continue
			}
			if getString(tool, "type") == OpenAIBlockFunction && present(tool, "function") {
				fn := getMap(tool, "function")
				declarations = append(declarations, map[string]any{
					"name":        sanitizeGeminiFunctionName(getString(fn, "name")),
					"description": getString(fn, "description"),
					"parameters":  cloneValue(defaultIfNil(fn["parameters"], map[string]any{"type": "object", "properties": map[string]any{}})),
				})
			}
		}
		if len(declarations) > 0 {
			result["tools"] = []any{map[string]any{"functionDeclarations": declarations}}
		}
	}
	if choice := body["tool_choice"]; choice != nil {
		if config := geminiToolConfig(choice); config != nil {
			result["toolConfig"] = config
		}
	}

	result["contents"] = normalizeGeminiContents(contents)
	return result
}

func geminiToOpenAIRequest(model string, body map[string]any, stream bool) map[string]any {
	result := map[string]any{
		"model":    model,
		"messages": []any{},
		"stream":   stream,
	}
	if config := getMap(body, "generationConfig"); config != nil {
		if maxOutput, ok := asFloat(config["maxOutputTokens"]); ok && maxOutput > 0 {
			result["max_tokens"] = adjustMaxTokens(map[string]any{"max_tokens": maxOutput, "tools": body["tools"]}, DefaultMaxTokens)
		}
		if present(config, "temperature") {
			result["temperature"] = config["temperature"]
		}
		if present(config, "topP") {
			result["top_p"] = config["topP"]
		}
		if stop := stopSequenceList(config["stopSequences"], 4); len(stop) > 0 {
			result["stop"] = stop
		}
		if present(config, "seed") {
			result["seed"] = config["seed"]
		}
		if count, ok := asFloat(config["candidateCount"]); ok && count >= 1 {
			result["n"] = int(count)
		}
		if present(config, "presencePenalty") {
			result["presence_penalty"] = config["presencePenalty"]
		}
		if present(config, "frequencyPenalty") {
			result["frequency_penalty"] = config["frequencyPenalty"]
		}
		if format := geminiResponseFormat(config); format != nil {
			result["response_format"] = format
		}
	}

	if present(body, "systemInstruction") {
		if text := extractGeminiText(body["systemInstruction"]); text != "" {
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, map[string]any{"role": RoleSystem, "content": text})
		}
	}

	if contents, ok := body["contents"].([]any); ok {
		for _, raw := range contents {
			converted := convertGeminiContent(asMap(raw))
			if converted == nil {
				continue
			}
			messages := getSlice(result, "messages")
			if list, ok := converted.([]any); ok {
				result["messages"] = append(messages, list...)
			} else {
				result["messages"] = append(messages, converted)
			}
		}
	}

	if tools, ok := body["tools"].([]any); ok {
		converted := []any{}
		for _, raw := range tools {
			tool := asMap(raw)
			for _, rawDeclaration := range getSlice(tool, "functionDeclarations") {
				declaration := asMap(rawDeclaration)
				converted = append(converted, map[string]any{
					"type": OpenAIBlockFunction,
					"function": map[string]any{
						"name":        declaration["name"],
						"description": getString(declaration, "description"),
						"parameters":  defaultIfNil(declaration["parameters"], map[string]any{"type": "object", "properties": map[string]any{}}),
					},
				})
			}
		}
		result["tools"] = converted
	}

	if config := getMap(body, "toolConfig"); config != nil {
		if choice := geminiToolChoice(config); choice != nil {
			result["tool_choice"] = choice
		}
	}

	return result
}

func convertGeminiContent(content map[string]any) any {
	if content == nil {
		return nil
	}
	role := RoleAssistant
	if getString(content, "role") == GeminiRoleUser {
		role = RoleUser
	}
	contentParts := getSlice(content, "parts")
	if contentParts == nil {
		return nil
	}
	parts := []any{}
	toolCalls := []any{}
	toolResults := []any{}
	for _, raw := range contentParts {
		part := asMap(raw)
		if part == nil {
			continue
		}
		if present(part, "text") {
			if text, ok := part["text"].(string); ok {
				parts = append(parts, map[string]any{"type": OpenAIBlockText, "text": text})
			}
		}
		if inline := getMap(part, "inlineData"); inline != nil {
			parts = append(parts, map[string]any{
				"type":      OpenAIBlockImageURL,
				"image_url": map[string]any{"url": encodeDataURI(getString(inline, "mimeType"), getString(inline, "data"))},
			})
		}
		if call := getMap(part, "functionCall"); call != nil {
			id := getString(call, "id")
			if id == "" {
				id = "call_" + getString(call, "name")
			}
			toolCalls = append(toolCalls, map[string]any{
				"id":   id,
				"type": OpenAIBlockFunction,
				"function": map[string]any{
					"name":      call["name"],
					"arguments": marshalString(defaultIfNil(call["args"], map[string]any{})),
				},
			})
		}
		if response := getMap(part, "functionResponse"); response != nil {
			id := getString(response, "id")
			if id == "" {
				id = "call_" + getString(response, "name")
			}
			contentResult := response["response"]
			if resultValue, ok := response["response"].(map[string]any); ok {
				contentResult = defaultIfNil(resultValue["result"], map[string]any{})
			}
			toolResults = append(toolResults, map[string]any{
				"role":         RoleTool,
				"tool_call_id": id,
				"content":      marshalString(contentResult),
			})
		}
	}

	var message any
	if len(toolCalls) > 0 {
		out := map[string]any{"role": RoleAssistant, "tool_calls": toolCalls}
		if len(parts) > 0 {
			if len(parts) == 1 {
				out["content"] = asMap(parts[0])["text"]
			} else {
				out["content"] = parts
			}
		}
		message = out
	} else if len(parts) > 0 {
		message = map[string]any{"role": role, "content": collapseTextParts(parts, false)}
	}

	if len(toolResults) > 0 {
		if message != nil {
			return append(append([]any{}, toolResults...), message)
		}
		return toolResults
	}
	return message
}

func extractGeminiText(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	object := asMap(content)
	if object == nil {
		return ""
	}
	texts := []string{}
	for _, raw := range getSlice(object, "parts") {
		texts = append(texts, getString(asMap(raw), "text"))
	}
	return joinStrings(texts, "")
}
