package translate

import "strings"

func cacheControl5m() map[string]any {
	return map[string]any{"type": "ephemeral"}
}

func cacheControl1h() map[string]any {
	return map[string]any{"type": "ephemeral", "ttl": "1h"}
}

var contentfulBlockTypes = map[string]bool{
	ClaudeBlockToolUse:         true,
	ClaudeBlockToolResult:      true,
	ClaudeBlockImage:           true,
	ClaudeBlockDocument:        true,
	ClaudeBlockContainerUpload: true,
}

func isContentfulBlock(block map[string]any) bool {
	if block == nil {
		return false
	}
	if getString(block, "type") == ClaudeBlockText {
		return strings.TrimSpace(getString(block, "text")) != ""
	}
	return contentfulBlockTypes[getString(block, "type")]
}

func hasValidContent(msg map[string]any) bool {
	if text, ok := msg["content"].(string); ok {
		return strings.TrimSpace(text) != ""
	}
	if content, ok := msg["content"].(map[string]any); ok {
		return isContentfulBlock(content)
	}
	if content, ok := msg["content"].([]any); ok {
		for _, raw := range content {
			if isContentfulBlock(asMap(raw)) {
				return true
			}
		}
	}
	return false
}

func normalizeMessageContent(msg map[string]any) map[string]any {
	content, ok := msg["content"].(map[string]any)
	if !ok {
		return msg
	}
	delete(content, "cache_control")
	msg["content"] = []any{content}
	return msg
}

func lastCacheableToolIndex(tools []any) int {
	for i := len(tools) - 1; i >= 0; i-- {
		tool := asMap(tools[i])
		if !getBool(tool, "defer_loading") {
			return i
		}
	}
	return -1
}

func countCacheControlBlocks(body map[string]any) int {
	count := 0
	if system, ok := body["system"].([]any); ok {
		for _, raw := range system {
			if asMap(raw)["cache_control"] != nil {
				count++
			}
		}
	}
	if tools, ok := body["tools"].([]any); ok {
		for _, raw := range tools {
			if asMap(raw)["cache_control"] != nil {
				count++
			}
		}
	}
	if messages, ok := body["messages"].([]any); ok {
		for _, rawMessage := range messages {
			msg := asMap(rawMessage)
			if content, ok := msg["content"].([]any); ok {
				for _, rawBlock := range content {
					if asMap(rawBlock)["cache_control"] != nil {
						count++
					}
				}
				continue
			}
			if content, ok := msg["content"].(map[string]any); ok && content["cache_control"] != nil {
				count++
			}
		}
	}
	return count
}

func fixToolUseOrdering(messages []any) []any {
	if len(messages) <= 1 {
		return messages
	}
	for _, raw := range messages {
		msg := asMap(raw)
		if getString(msg, "role") != RoleAssistant {
			continue
		}
		content, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		hasToolUse := false
		for _, rawBlock := range content {
			if getString(asMap(rawBlock), "type") == ClaudeBlockToolUse {
				hasToolUse = true
				break
			}
		}
		if !hasToolUse {
			continue
		}
		kept := []any{}
		foundToolUse := false
		for _, rawBlock := range content {
			block := asMap(rawBlock)
			blockType := getString(block, "type")
			switch {
			case blockType == ClaudeBlockToolUse:
				foundToolUse = true
				kept = append(kept, block)
			case blockType == ClaudeBlockThinking || blockType == ClaudeBlockRedactedThinking:
				kept = append(kept, block)
			case !foundToolUse:
				kept = append(kept, block)
			}
		}
		msg["content"] = kept
	}

	merged := []any{}
	for _, raw := range messages {
		msg := asMap(raw)
		var last map[string]any
		if len(merged) > 0 {
			last = asMap(merged[len(merged)-1])
		}
		if last != nil && getString(last, "role") == getString(msg, "role") {
			lastContent := asContentArray(last["content"])
			msgContent := asContentArray(msg["content"])
			toolResults := []any{}
			otherContent := []any{}
			for _, block := range append(append([]any{}, lastContent...), msgContent...) {
				if getString(asMap(block), "type") == ClaudeBlockToolResult {
					toolResults = append(toolResults, block)
				} else {
					otherContent = append(otherContent, block)
				}
			}
			last["content"] = append(toolResults, otherContent...)
			continue
		}
		merged = append(merged, map[string]any{
			"role":    msg["role"],
			"content": append([]any{}, asContentArray(msg["content"])...),
		})
	}
	return merged
}

func asContentArray(content any) []any {
	if blocks, ok := content.([]any); ok {
		return blocks
	}
	return []any{map[string]any{"type": ClaudeBlockText, "text": content}}
}

func ensureTrailingUserTurn(messages []any, originalLastRole string) []any {
	if originalLastRole == RoleAssistant {
		return messages
	}
	if len(messages) == 0 {
		return messages
	}
	if getString(asMap(messages[len(messages)-1]), "role") != RoleAssistant {
		return messages
	}
	return append(messages, map[string]any{
		"role":    RoleUser,
		"content": []any{map[string]any{"type": ClaudeBlockText, "text": "Continue."}},
	})
}

func markLastCacheableBlock(msg map[string]any) bool {
	content, ok := msg["content"].([]any)
	if !ok {
		return false
	}
	for i := len(content) - 1; i >= 0; i-- {
		block := asMap(content[i])
		if block == nil {
			continue
		}
		blockType := getString(block, "type")
		if blockType == ClaudeBlockThinking || blockType == ClaudeBlockRedactedThinking {
			continue
		}
		block["cache_control"] = cacheControl5m()
		return true
	}
	return false
}

func markFinalToolResults(body map[string]any) bool {
	messages, ok := body["messages"].([]any)
	if !ok || len(messages) == 0 {
		return false
	}
	last := asMap(messages[len(messages)-1])
	if getString(last, "role") != RoleUser {
		return false
	}
	content, ok := last["content"].([]any)
	if !ok {
		return false
	}
	hasToolResult := false
	for _, rawBlock := range content {
		block := asMap(rawBlock)
		if getString(block, "type") == ClaudeBlockToolResult {
			hasToolResult = true
		}
		if block["cache_control"] != nil {
			return false
		}
	}
	if !hasToolResult {
		return false
	}
	if countCacheControlBlocks(body) >= 4 {
		return false
	}
	return markLastCacheableBlock(last)
}

func prepareClaudeRequest(body map[string]any) map[string]any {
	if maxTokens, ok := asFloat(body["max_tokens"]); ok && maxTokens > 0 {
		ceiling := float64(DefaultMaxTokens)
		if maxTokens > ceiling {
			maxTokens = ceiling
			body["max_tokens"] = int(maxTokens)
		}
		thinking := getMap(body, "thinking")
		if getString(thinking, "type") == "enabled" {
			budget, _ := asFloat(thinking["budget_tokens"])
			if budget > 0 && budget >= maxTokens {
				maxTokens = budget + 1024
				if maxTokens > ceiling {
					maxTokens = ceiling
				}
				body["max_tokens"] = int(maxTokens)
				if budget >= maxTokens {
					nextBudget := maxTokens - 1024
					if nextBudget < 1024 {
						nextBudget = 1024
					}
					thinking["budget_tokens"] = int(nextBudget)
				}
			}
		}
	}

	if system, ok := body["system"].([]any); ok {
		last := len(system) - 1
		for i, raw := range system {
			block := asMap(raw)
			if block == nil {
				continue
			}
			if i == last {
				block["cache_control"] = cacheControl1h()
			} else {
				delete(block, "cache_control")
			}
		}
	}

	if messages, ok := body["messages"].([]any); ok {
		originalLastRole := ""
		if len(messages) > 0 {
			originalLastRole = getString(asMap(messages[len(messages)-1]), "role")
		}
		filtered := make([]any, 0, len(messages))
		for i, raw := range messages {
			msg := asMap(raw)
			if msg == nil {
				continue
			}
			normalizeMessageContent(msg)
			if content, ok := msg["content"].([]any); ok {
				for _, rawBlock := range content {
					delete(asMap(rawBlock), "cache_control")
				}
			}
			isFinalAssistant := i == len(messages)-1 && getString(msg, "role") == RoleAssistant
			if isFinalAssistant || hasValidContent(msg) {
				filtered = append(filtered, msg)
			}
		}
		filtered = fixToolUseOrdering(filtered)
		filtered = ensureTrailingUserTurn(filtered, originalLastRole)
		body["messages"] = filtered

		lastAssistantProcessed := false
		for i := len(filtered) - 1; i >= 0; i-- {
			msg := asMap(filtered[i])
			if getString(msg, "role") != RoleAssistant {
				continue
			}
			content, ok := msg["content"].([]any)
			if !ok {
				continue
			}
			if !lastAssistantProcessed && len(content) > 0 {
				for j := len(content) - 1; j >= 0; j-- {
					block := asMap(content[j])
					blockType := getString(block, "type")
					if blockType != ClaudeBlockThinking && blockType != ClaudeBlockRedactedThinking {
						block["cache_control"] = cacheControl5m()
						break
					}
				}
				lastAssistantProcessed = true
			}
			kept := make([]any, 0, len(content))
			for _, rawBlock := range content {
				block := asMap(rawBlock)
				if getString(block, "type") == ClaudeBlockThinking && strings.TrimSpace(getString(block, "thinking")) == "" {
					continue
				}
				kept = append(kept, block)
			}
			msg["content"] = kept
		}
	}

	if tools, ok := body["tools"].([]any); ok {
		last := lastCacheableToolIndex(tools)
		for i, raw := range tools {
			tool := asMap(raw)
			if tool == nil {
				continue
			}
			delete(tool, "cache_control")
			if i == last {
				tool["cache_control"] = cacheControl1h()
			}
		}
		if len(tools) == 0 {
			delete(body, "tools")
			delete(body, "tool_choice")
		}
	}

	markFinalToolResults(body)
	return body
}
