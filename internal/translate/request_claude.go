package translate

func openaiToClaudeRequest(model string, body map[string]any, stream bool) map[string]any {
	result := map[string]any{
		"model":      model,
		"max_tokens": adjustMaxTokens(body, DefaultMaxTokens),
		"stream":     stream,
	}
	if present(body, "temperature") {
		result["temperature"] = body["temperature"]
	}
	if present(body, "top_p") {
		result["top_p"] = body["top_p"]
	}
	if present(body, "top_k") {
		result["top_k"] = body["top_k"]
	}
	if stop := stopSequenceList(body["stop"], 4); len(stop) > 0 {
		result["stop_sequences"] = stop
	}
	if user := validAnthropicUserID(body["user"]); user != "" {
		result["metadata"] = map[string]any{"user_id": user}
	} else if user := validAnthropicUserID(getMap(body, "metadata")["user_id"]); user != "" {
		result["metadata"] = map[string]any{"user_id": user}
	}

	systemParts := []string{}
	if messages, ok := body["messages"].([]any); ok {
		for _, raw := range messages {
			msg := asMap(raw)
			role := getString(msg, "role")
			if role != RoleSystem && role != RoleDeveloper {
				continue
			}
			textParts := []string{}
			if content, ok := msg["content"].([]any); ok {
				for _, rawPart := range content {
					part := asMap(rawPart)
					if getString(part, "type") == OpenAIBlockText {
						if text, ok := part["text"].(string); ok {
							textParts = append(textParts, text)
						}
					}
				}
			} else if text, ok := msg["content"].(string); ok {
				textParts = append(textParts, text)
			}
			for _, text := range textParts {
				stripped := stripAnthropicBillingHeader(text)
				if stripped != "" {
					systemParts = append(systemParts, stripped)
				}
			}
		}
	}

	result["messages"] = []any{}
	nonSystem := []any{}
	if messages, ok := body["messages"].([]any); ok {
		for _, raw := range messages {
			role := getString(asMap(raw), "role")
			if role != RoleSystem && role != RoleDeveloper {
				nonSystem = append(nonSystem, raw)
			}
		}
	}

	currentRole := ""
	currentParts := []any{}
	flushCurrent := func() {
		if currentRole != "" && len(currentParts) > 0 {
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, map[string]any{"role": currentRole, "content": currentParts})
			currentParts = []any{}
		}
	}

	for _, raw := range nonSystem {
		msg := asMap(raw)
		role := getString(msg, "role")
		newRole := RoleAssistant
		if role == RoleUser || role == RoleTool {
			newRole = RoleUser
		}
		blocks := contentBlocksFromMessage(msg)
		hasToolUse := false
		hasToolResult := false
		for _, rawBlock := range blocks {
			switch getString(asMap(rawBlock), "type") {
			case ClaudeBlockToolUse:
				hasToolUse = true
			case ClaudeBlockToolResult:
				hasToolResult = true
			}
		}

		if hasToolResult {
			toolResultBlocks := []any{}
			otherBlocks := []any{}
			for _, rawBlock := range blocks {
				if getString(asMap(rawBlock), "type") == ClaudeBlockToolResult {
					toolResultBlocks = append(toolResultBlocks, rawBlock)
				} else {
					otherBlocks = append(otherBlocks, rawBlock)
				}
			}
			flushCurrent()
			if len(toolResultBlocks) > 0 {
				messages := getSlice(result, "messages")
				result["messages"] = append(messages, map[string]any{"role": RoleUser, "content": toolResultBlocks})
			}
			if len(otherBlocks) > 0 {
				currentRole = newRole
				currentParts = append(currentParts, otherBlocks...)
			}
			continue
		}

		if currentRole != newRole {
			flushCurrent()
			currentRole = newRole
		}
		currentParts = append(currentParts, blocks...)
		if hasToolUse {
			flushCurrent()
		}
	}
	flushCurrent()

	if messages, ok := result["messages"].([]any); ok {
		for i := len(messages) - 1; i >= 0; i-- {
			message := asMap(messages[i])
			if getString(message, "role") != RoleAssistant {
				continue
			}
			content, ok := message["content"].([]any)
			if !ok || len(content) == 0 {
				continue
			}
			for j := len(content) - 1; j >= 0; j-- {
				block := asMap(content[j])
				blockType := getString(block, "type")
				if blockType == ClaudeBlockText || blockType == ClaudeBlockToolUse || blockType == ClaudeBlockToolResult || blockType == ClaudeBlockImage {
					block["cache_control"] = cacheControl5m()
					break
				}
			}
			break
		}
	}

	if responseFormat := getMap(body, "response_format"); responseFormat != nil {
		switch getString(responseFormat, "type") {
		case "json_schema":
			if schema := getMap(getMap(responseFormat, "json_schema"), "schema"); schema != nil {
				systemParts = append(systemParts, "You must respond with valid JSON that strictly follows this JSON schema:\n```json\n"+marshalIndent(schema)+"\n```\nRespond ONLY with the JSON object, no other text.")
			}
		case "json_object":
			systemParts = append(systemParts, "You must respond with valid JSON. Respond ONLY with a JSON object, no other text.")
		}
	}

	claudeCodePrompt := map[string]any{"type": ClaudeBlockText, "text": ClaudeSystemPrompt}
	if len(systemParts) > 0 {
		result["system"] = []any{
			claudeCodePrompt,
			map[string]any{
				"type":          ClaudeBlockText,
				"text":          joinStrings(systemParts, "\n"),
				"cache_control": map[string]any{"type": "ephemeral", "ttl": "1h"},
			},
		}
	} else {
		result["system"] = []any{claudeCodePrompt}
	}

	if tools, ok := body["tools"].([]any); ok {
		converted := []any{}
		for _, raw := range tools {
			tool := asMap(raw)
			if tool == nil {
				continue
			}
			if toolType := getString(tool, "type"); toolType != "" && toolType != OpenAIBlockFunction {
				converted = append(converted, tool)
				continue
			}
			toolData := getMap(tool, "function")
			if toolData == nil {
				toolData = tool
			}
			name := getString(toolData, "name")
			converted = append(converted, map[string]any{
				"name":         name,
				"description":  getString(toolData, "description"),
				"input_schema": defaultIfNil(toolData["parameters"], defaultIfNil(toolData["input_schema"], map[string]any{"type": "object", "properties": map[string]any{}, "required": []any{}})),
			})
		}
		if len(converted) > 0 {
			asMap(converted[len(converted)-1])["cache_control"] = map[string]any{"type": "ephemeral", "ttl": "1h"}
		}
		result["tools"] = converted
	}

	choice := body["tool_choice"]
	parallel, hasParallel := body["parallel_tool_calls"].(bool)
	if choice != nil || hasParallel {
		converted := convertOpenAIToolChoice(choice)
		if hasParallel {
			if object, ok := converted.(map[string]any); ok && getString(object, "type") != "none" {
				object["disable_parallel_tool_use"] = !parallel
				converted = object
			}
		}
		result["tool_choice"] = converted
	}

	return result
}

func contentBlocksFromMessage(msg map[string]any) []any {
	blocks := []any{}
	switch getString(msg, "role") {
	case RoleTool:
		blocks = append(blocks, buildToolResultBlock(msg["tool_call_id"], convertToolResultContent(msg["content"]), msg))
	case RoleUser:
		if text, ok := msg["content"].(string); ok {
			if text != "" {
				blocks = append(blocks, map[string]any{"type": ClaudeBlockText, "text": text})
			}
		} else if content, ok := msg["content"].([]any); ok {
			for _, raw := range content {
				part := asMap(raw)
				if part == nil {
					continue
				}
				switch getString(part, "type") {
				case OpenAIBlockText:
					if text, ok := part["text"].(string); ok && text != "" {
						blocks = append(blocks, map[string]any{"type": ClaudeBlockText, "text": text})
					}
				case ClaudeBlockToolResult:
					blocks = append(blocks, buildToolResultBlock(part["tool_use_id"], part["content"], part))
				case OpenAIBlockImageURL:
					url := getString(getMap(part, "image_url"), "url")
					if mimeType, data, ok := parseDataURI(url); ok {
						blocks = append(blocks, map[string]any{
							"type":   ClaudeBlockImage,
							"source": map[string]any{"type": "base64", "media_type": mimeType, "data": data},
						})
					} else if isHTTPURL(url) {
						blocks = append(blocks, map[string]any{"type": ClaudeBlockImage, "source": map[string]any{"type": "url", "url": url}})
					}
				case OpenAIBlockImage:
					if source := getMap(part, "source"); source != nil {
						blocks = append(blocks, map[string]any{"type": ClaudeBlockImage, "source": source})
					}
				case OpenAIBlockFile:
					file := getMap(part, "file")
					if mimeType, data, ok := parseDataURI(file["file_data"]); ok && mimeType == "application/pdf" {
						blocks = append(blocks, map[string]any{
							"type":   ClaudeBlockDocument,
							"source": map[string]any{"type": "base64", "media_type": mimeType, "data": data},
						})
					}
				}
			}
		}
	case RoleAssistant:
		if content, ok := msg["content"].([]any); ok {
			for _, raw := range content {
				part := asMap(raw)
				if part == nil {
					continue
				}
				switch getString(part, "type") {
				case OpenAIBlockText:
					if text, ok := part["text"].(string); ok && text != "" {
						blocks = append(blocks, map[string]any{"type": ClaudeBlockText, "text": text})
					}
				case ClaudeBlockToolUse:
					blocks = append(blocks, map[string]any{
						"type": ClaudeBlockToolUse, "id": part["id"], "name": part["name"], "input": part["input"],
					})
				case ClaudeBlockThinking:
					thinking := map[string]any{}
					for key, value := range part {
						if key != "cache_control" {
							thinking[key] = value
						}
					}
					blocks = append(blocks, thinking)
				}
			}
		} else if msg["content"] != nil {
			text := ""
			if value, ok := msg["content"].(string); ok {
				text = value
			} else {
				text = extractTextContent(msg["content"], "\n")
			}
			if text != "" {
				blocks = append(blocks, map[string]any{"type": ClaudeBlockText, "text": text})
			}
		}
		if toolCalls, ok := msg["tool_calls"].([]any); ok {
			for _, raw := range toolCalls {
				call := asMap(raw)
				if getString(call, "type") != OpenAIBlockFunction {
					continue
				}
				fn := getMap(call, "function")
				blocks = append(blocks, map[string]any{
					"type":  ClaudeBlockToolUse,
					"id":    call["id"],
					"name":  fn["name"],
					"input": safeParseJSON(fn["arguments"], fn["arguments"]),
				})
			}
		}
	}
	return blocks
}

func convertToolResultContent(content any) any {
	items, ok := content.([]any)
	if !ok {
		return content
	}
	parts := []any{}
	for _, raw := range items {
		part := asMap(raw)
		if part == nil {
			continue
		}
		switch getString(part, "type") {
		case OpenAIBlockText:
			if text, ok := part["text"].(string); ok && text != "" {
				parts = append(parts, map[string]any{"type": ClaudeBlockText, "text": text})
			}
		case OpenAIBlockImageURL:
			url := getString(getMap(part, "image_url"), "url")
			if mimeType, data, ok := parseDataURI(url); ok {
				parts = append(parts, map[string]any{
					"type":   ClaudeBlockImage,
					"source": map[string]any{"type": "base64", "media_type": mimeType, "data": data},
				})
			} else if isHTTPURL(url) {
				parts = append(parts, map[string]any{"type": ClaudeBlockImage, "source": map[string]any{"type": "url", "url": url}})
			}
		case ClaudeBlockImage:
			if source := getMap(part, "source"); source != nil {
				parts = append(parts, map[string]any{"type": ClaudeBlockImage, "source": source})
			}
		}
	}
	if len(parts) > 0 {
		return parts
	}
	return content
}

func resolveToolResultIsError(source map[string]any) bool {
	if source == nil {
		return false
	}
	if value, ok := source["is_error"].(bool); ok && value {
		return true
	}
	return getString(source, "status") == "error"
}

func buildToolResultBlock(toolUseID any, content any, source map[string]any) map[string]any {
	return map[string]any{
		"type":        ClaudeBlockToolResult,
		"tool_use_id": toolUseID,
		"content":     content,
		"is_error":    resolveToolResultIsError(source),
	}
}

func convertOpenAIToolChoice(choice any) any {
	if choice == nil {
		return map[string]any{"type": "auto"}
	}
	if text, ok := choice.(string); ok {
		switch text {
		case "required":
			return map[string]any{"type": "any"}
		case "none":
			return map[string]any{"type": "none"}
		default:
			return map[string]any{"type": "auto"}
		}
	}
	if object, ok := choice.(map[string]any); ok {
		if name := getString(getMap(object, "function"), "name"); name != "" {
			return map[string]any{"type": "tool", "name": name}
		}
		if name := getString(object, "name"); name != "" {
			return map[string]any{"type": "tool", "name": name}
		}
		switch getString(object, "type") {
		case "auto":
			return map[string]any{"type": "auto"}
		case "any", "required", "tool":
			return map[string]any{"type": "any"}
		case "none":
			return map[string]any{"type": "none"}
		case "function":
			return map[string]any{"type": "auto"}
		}
	}
	return map[string]any{"type": "auto"}
}

func claudeToOpenAIRequest(model string, body map[string]any, stream bool) map[string]any {
	result := map[string]any{
		"model":    model,
		"messages": []any{},
		"stream":   stream,
	}
	if maxTokens, ok := asFloat(body["max_tokens"]); ok && maxTokens > 0 {
		result["max_tokens"] = adjustMaxTokens(body, DefaultMaxTokens)
	}
	if present(body, "temperature") {
		result["temperature"] = body["temperature"]
	}
	if present(body, "top_p") {
		result["top_p"] = body["top_p"]
	}
	if stop := stopSequenceList(body["stop_sequences"], 4); len(stop) > 0 {
		result["stop"] = stop
	}
	if user := validAnthropicUserID(getMap(body, "metadata")["user_id"]); user != "" {
		result["user"] = user
	}

	if present(body, "system") {
		systemContent := ""
		if system, ok := body["system"].([]any); ok {
			texts := []string{}
			for _, raw := range system {
				text := stripAnthropicBillingHeader(asMap(raw)["text"])
				if text != "" {
					texts = append(texts, text)
				}
			}
			systemContent = joinStrings(texts, "\n")
		} else {
			systemContent = stripAnthropicBillingHeader(body["system"])
		}
		if systemContent != "" {
			messages := getSlice(result, "messages")
			result["messages"] = append(messages, map[string]any{"role": RoleSystem, "content": systemContent})
		}
	}

	if messages, ok := body["messages"].([]any); ok {
		for _, raw := range messages {
			converted := convertClaudeMessage(asMap(raw))
			if converted == nil {
				continue
			}
			existing := getSlice(result, "messages")
			if list, ok := converted.([]any); ok {
				result["messages"] = append(existing, list...)
			} else {
				result["messages"] = append(existing, converted)
			}
		}
	}

	result["messages"] = fixMissingToolResponsesOpenAI(getSlice(result, "messages"))

	if tools, ok := body["tools"].([]any); ok {
		converted := []any{}
		for _, raw := range tools {
			tool := asMap(raw)
			converted = append(converted, map[string]any{
				"type": OpenAIBlockFunction,
				"function": map[string]any{
					"name":        tool["name"],
					"description": getString(tool, "description"),
					"parameters":  defaultIfNil(tool["input_schema"], map[string]any{"type": "object", "properties": map[string]any{}}),
				},
			})
		}
		result["tools"] = converted
	}

	if choice := body["tool_choice"]; choice != nil {
		result["tool_choice"] = convertClaudeToolChoice(choice)
		if object := asMap(choice); object != nil {
			if parallel, ok := object["disable_parallel_tool_use"].(bool); ok {
				result["parallel_tool_calls"] = !parallel
			}
		}
	}
	if format := claudeResponseFormat(body); format != nil {
		result["response_format"] = format
	}

	if present(body, "reasoning_effort") {
		result["reasoning_effort"] = body["reasoning_effort"]
	} else if effort, ok := getMap(body, "output_config")["effort"]; ok {
		result["reasoning_effort"] = effort
	} else if effort, ok := getMap(body, "reasoning")["effort"]; ok {
		result["reasoning_effort"] = effort
	}

	if present(body, "reasoning") {
		result["reasoning"] = body["reasoning"]
	}

	return result
}

func fixMissingToolResponsesOpenAI(messages []any) []any {
	for i := 0; i < len(messages); i++ {
		msg := asMap(messages[i])
		if getString(msg, "role") != RoleAssistant {
			continue
		}
		toolCalls := getSlice(msg, "tool_calls")
		if len(toolCalls) == 0 {
			continue
		}
		ids := make([]string, 0, len(toolCalls))
		for _, raw := range toolCalls {
			ids = append(ids, getString(asMap(raw), "id"))
		}
		responded := map[string]bool{}
		insertPosition := i + 1
		for j := i + 1; j < len(messages); j++ {
			next := asMap(messages[j])
			if getString(next, "role") == RoleTool && getString(next, "tool_call_id") != "" {
				responded[getString(next, "tool_call_id")] = true
				insertPosition = j + 1
				continue
			}
			break
		}
		missing := []any{}
		for _, id := range ids {
			if responded[id] {
				continue
			}
			missing = append(missing, map[string]any{
				"role":         RoleTool,
				"tool_call_id": id,
				"content":      "[No response received]",
			})
		}
		if len(missing) == 0 {
			continue
		}
		next := append([]any{}, messages[:insertPosition]...)
		next = append(next, missing...)
		next = append(next, messages[insertPosition:]...)
		messages = next
		i = insertPosition + len(missing) - 1
	}
	return messages
}

func systemReminderText(content any) string {
	parts := []string{}
	if items, ok := content.([]any); ok {
		for _, raw := range items {
			block := asMap(raw)
			if getString(block, "type") != ClaudeBlockText {
				continue
			}
			parts = append(parts, getString(block, "text"))
		}
	} else if text, ok := content.(string); ok {
		parts = append(parts, text)
	}
	text := ""
	for _, part := range parts {
		if part == "" {
			continue
		}
		if text != "" {
			text += "\n"
		}
		text += part
	}
	if stringsTrim(text) == "" {
		return ""
	}
	return "<instructions>\n" + text + "\n</instructions>"
}

func convertClaudeMessage(msg map[string]any) any {
	if msg == nil {
		return nil
	}
	if content, ok := msg["content"].(map[string]any); ok {
		msg = cloneMap(msg)
		msg["content"] = []any{content}
	}
	role := getString(msg, "role")
	if role == RoleSystem {
		text := systemReminderText(msg["content"])
		if text == "" {
			return nil
		}
		return map[string]any{"role": RoleUser, "content": text}
	}
	outRole := RoleAssistant
	if role == RoleUser || role == RoleTool {
		outRole = RoleUser
	}

	if text, ok := msg["content"].(string); ok {
		return map[string]any{"role": outRole, "content": text}
	}

	content, ok := msg["content"].([]any)
	if !ok {
		return nil
	}
	parts := []any{}
	toolCalls := []any{}
	toolResults := []any{}

	for _, raw := range content {
		block := asMap(raw)
		if block == nil {
			continue
		}
		switch getString(block, "type") {
		case ClaudeBlockText:
			parts = append(parts, map[string]any{"type": OpenAIBlockText, "text": block["text"]})
		case ClaudeBlockImage:
			source := getMap(block, "source")
			if getString(source, "type") == "base64" {
				parts = append(parts, map[string]any{
					"type":      OpenAIBlockImageURL,
					"image_url": map[string]any{"url": encodeDataURI(getString(source, "media_type"), getString(source, "data"))},
				})
			}
		case ClaudeBlockToolUse:
			input, exists := block["input"]
			if !exists || input == nil {
				input = map[string]any{}
			}
			toolCalls = append(toolCalls, map[string]any{
				"id":   block["id"],
				"type": OpenAIBlockFunction,
				"function": map[string]any{
					"name":      block["name"],
					"arguments": marshalString(input),
				},
			})
		case ClaudeBlockToolResult:
			resultContent := ""
			resultImages := []any{}
			switch value := block["content"].(type) {
			case string:
				resultContent = value
			case []any:
				for _, rawContent := range value {
					item := asMap(rawContent)
					if getString(item, "type") == ClaudeBlockImage && getString(getMap(item, "source"), "type") == "base64" {
						source := getMap(item, "source")
						resultImages = append(resultImages, map[string]any{
							"type":      OpenAIBlockImageURL,
							"image_url": map[string]any{"url": encodeDataURI(getString(source, "media_type"), getString(source, "data"))},
						})
					}
				}
				texts := []string{}
				for _, rawContent := range value {
					item := asMap(rawContent)
					if getString(item, "type") == ClaudeBlockText {
						texts = append(texts, getString(item, "text"))
					}
				}
				resultContent = joinStrings(texts, "\n")
				if resultContent == "" && len(resultImages) == 0 {
					resultContent = marshalString(value)
				}
			default:
				if value != nil {
					resultContent = marshalString(value)
				}
			}
			toolResults = append(toolResults, map[string]any{
				"role":         RoleTool,
				"tool_call_id": block["tool_use_id"],
				"content":      resultContent,
			})
			if len(resultImages) > 0 {
				parts = append(parts, map[string]any{"type": OpenAIBlockText, "text": "[Image from tool result " + getString(block, "tool_use_id") + "]"})
				parts = append(parts, resultImages...)
			}
		}
	}

	if len(toolResults) > 0 {
		if len(parts) > 0 {
			return append(append([]any{}, toolResults...), map[string]any{"role": RoleUser, "content": collapseTextParts(parts, false)})
		}
		return toolResults
	}
	if len(toolCalls) > 0 {
		out := map[string]any{"role": RoleAssistant}
		if len(parts) > 0 {
			out["content"] = collapseTextParts(parts, false)
		}
		out["tool_calls"] = toolCalls
		return out
	}
	if len(parts) > 0 {
		return map[string]any{"role": outRole, "content": collapseTextParts(parts, false)}
	}
	if len(content) == 0 {
		return map[string]any{"role": outRole, "content": ""}
	}
	return nil
}

func convertClaudeToolChoice(choice any) any {
	if choice == nil {
		return "auto"
	}
	if text, ok := choice.(string); ok {
		return text
	}
	object := asMap(choice)
	switch getString(object, "type") {
	case "auto":
		return "auto"
	case "any":
		return "required"
	case "none":
		return "none"
	case "tool":
		return map[string]any{"type": OpenAIBlockFunction, "function": map[string]any{"name": object["name"]}}
	default:
		return "auto"
	}
}
