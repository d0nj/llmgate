package translate

import "strings"

func filterToOpenAIFormat(body map[string]any, preserveCacheControl bool) map[string]any {
	messages := getSlice(body, "messages")
	if messages == nil {
		return body
	}

	mapped := make([]any, 0, len(messages))
	for _, raw := range messages {
		msg := asMap(raw)
		if msg == nil {
			mapped = append(mapped, raw)
			continue
		}
		if getString(msg, "role") == RoleDeveloper {
			msg = cloneMap(msg)
			msg["role"] = RoleSystem
		}
		if getString(msg, "role") == RoleTool {
			mapped = append(mapped, msg)
			continue
		}
		if getString(msg, "role") == RoleAssistant && present(msg, "tool_calls") {
			mapped = append(mapped, msg)
			continue
		}
		if _, ok := msg["content"].(string); ok {
			mapped = append(mapped, msg)
			continue
		}
		if content, ok := msg["content"].([]any); ok {
			filtered := make([]any, 0, len(content))
			for _, rawBlock := range content {
				block := asMap(rawBlock)
				if block == nil {
					continue
				}
				blockType := getString(block, "type")
				if blockType == ClaudeBlockThinking || blockType == ClaudeBlockRedactedThinking {
					continue
				}
				if containsString(validOpenAIContentTypes, blockType) {
					filtered = append(filtered, stripOpenAIBlock(block, preserveCacheControl))
				} else if blockType == ClaudeBlockToolResult {
					filtered = append(filtered, stripOpenAIBlock(block, preserveCacheControl))
				}
			}
			if len(filtered) == 0 {
				filtered = append(filtered, map[string]any{"type": OpenAIBlockText, "text": ""})
			}
			copied := cloneMap(msg)
			copied["content"] = filtered
			mapped = append(mapped, copied)
			continue
		}
		mapped = append(mapped, msg)
	}

	kept := make([]any, 0, len(mapped))
	for _, raw := range mapped {
		msg := asMap(raw)
		if msg == nil {
			kept = append(kept, raw)
			continue
		}
		if getString(msg, "role") == RoleTool {
			kept = append(kept, msg)
			continue
		}
		if getString(msg, "role") == RoleAssistant && present(msg, "tool_calls") {
			kept = append(kept, msg)
			continue
		}
		if content, ok := msg["content"].(string); ok {
			if strings.TrimSpace(content) != "" {
				kept = append(kept, msg)
			}
			continue
		}
		if content, ok := msg["content"].([]any); ok {
			keep := false
			for _, rawBlock := range content {
				block := asMap(rawBlock)
				blockType := getString(block, "type")
				if blockType == OpenAIBlockText {
					if text := getString(block, "text"); strings.TrimSpace(text) != "" {
						keep = true
						break
					}
					continue
				}
				keep = true
				break
			}
			if keep {
				kept = append(kept, msg)
			}
			continue
		}
		kept = append(kept, msg)
	}
	body["messages"] = kept

	if tools, ok := body["tools"].([]any); ok && len(tools) == 0 {
		delete(body, "tools")
	}

	if tools, ok := body["tools"].([]any); ok && len(tools) > 0 {
		normalized := []any{}
		for _, raw := range tools {
			tool := asMap(raw)
			if tool == nil {
				normalized = append(normalized, raw)
				continue
			}
			if getString(tool, "type") == OpenAIBlockFunction && present(tool, "function") {
				normalized = append(normalized, tool)
				continue
			}
			if name := getString(tool, "name"); name != "" && (present(tool, "input_schema") || present(tool, "description")) {
				normalized = append(normalized, map[string]any{
					"type": OpenAIBlockFunction,
					"function": map[string]any{
						"name":        name,
						"description": getString(tool, "description"),
						"parameters":  defaultIfNil(tool["input_schema"], map[string]any{"type": "object", "properties": map[string]any{}}),
					},
				})
				continue
			}
			if declarations, ok := tool["functionDeclarations"].([]any); ok {
				for _, rawDeclaration := range declarations {
					declaration := asMap(rawDeclaration)
					normalized = append(normalized, map[string]any{
						"type": OpenAIBlockFunction,
						"function": map[string]any{
							"name":        declaration["name"],
							"description": getString(declaration, "description"),
							"parameters":  defaultIfNil(declaration["parameters"], map[string]any{"type": "object", "properties": map[string]any{}}),
						},
					})
				}
				continue
			}
			normalized = append(normalized, tool)
		}
		body["tools"] = normalized
	}

	if choice, ok := body["tool_choice"].(map[string]any); ok {
		switch getString(choice, "type") {
		case "auto":
			body["tool_choice"] = "auto"
		case "any":
			body["tool_choice"] = "required"
		case "tool":
			if name := getString(choice, "name"); name != "" {
				body["tool_choice"] = map[string]any{"type": OpenAIBlockFunction, "function": map[string]any{"name": name}}
			}
		}
	}

	return body
}

func stripOpenAIBlock(block map[string]any, preserveCacheControl bool) map[string]any {
	out := make(map[string]any, len(block))
	for key, value := range block {
		if key == "signature" {
			continue
		}
		if key == "cache_control" && !preserveCacheControl {
			continue
		}
		out[key] = value
	}
	return out
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func defaultIfNil(value any, fallback any) any {
	if value == nil {
		return fallback
	}
	return value
}
