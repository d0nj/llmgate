package translate

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

var claudeLegacyToolPrefix = "proxy_"
var digitsOnlyRe = regexp.MustCompile(`^\d+$`)
var signedDigitsRe = regexp.MustCompile(`^-?\d+$`)
var pdfPagesRe = regexp.MustCompile(`^\d+(?:-\d+)?$`)

func sanitizeToolArgs(toolName, argsJSON string) string {
	var args map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return argsJSON
	}
	name := strings.TrimPrefix(toolName, claudeLegacyToolPrefix)
	if name == "Read" {
		sanitizeReadArgs(args)
	}
	data, err := json.Marshal(args)
	if err != nil {
		return argsJSON
	}
	return string(data)
}

func sanitizeReadArgs(args map[string]any) {
	if text, ok := args["limit"].(string); ok && digitsOnlyRe.MatchString(text) {
		if value, err := strconv.Atoi(text); err == nil {
			args["limit"] = value
		}
	}
	if text, ok := args["offset"].(string); ok && signedDigitsRe.MatchString(text) {
		if value, err := strconv.Atoi(text); err == nil {
			args["offset"] = value
		}
	}
	if value, ok := asFloat(args["limit"]); ok {
		if value > 2000 {
			args["limit"] = 2000
		}
		if value < 1 {
			delete(args, "limit")
		}
	}
	if value, ok := asFloat(args["offset"]); ok && value < 0 {
		args["offset"] = 0
	}
	if _, exists := args["pages"]; exists && !isValidPDFPagesArg(args["file_path"], args["pages"]) {
		delete(args, "pages")
	}
}

func isValidPDFPagesArg(filePath any, pages any) bool {
	path, ok := filePath.(string)
	if !ok || !strings.HasSuffix(strings.ToLower(path), ".pdf") {
		return false
	}
	text, ok := pages.(string)
	return ok && pdfPagesRe.MatchString(text)
}

func stopThinkingBlock(state *State, results *[]map[string]any) {
	if !state.ThinkingBlockStarted {
		return
	}
	*results = append(*results, map[string]any{
		"type":  ClaudeEventContentBlockStop,
		"index": state.ThinkingBlockIndex,
	})
	state.ThinkingBlockStarted = false
}

func stopTextBlock(state *State, results *[]map[string]any) {
	if !state.TextBlockStarted || state.TextBlockClosed {
		return
	}
	state.TextBlockClosed = true
	*results = append(*results, map[string]any{
		"type":  ClaudeEventContentBlockStop,
		"index": state.TextBlockIndex,
	})
	state.TextBlockStarted = false
}

func openaiToClaudeResponse(chunk map[string]any, state *State) []map[string]any {
	choices := getSlice(chunk, "choices")
	if chunk == nil || len(choices) == 0 {
		return nil
	}
	results := []map[string]any{}
	choice := asMap(choices[0])
	delta := getMap(choice, "delta")

	if usage := getMap(chunk, "usage"); usage != nil {
		state.Usage = claudeUsageFromTokens(tokens.FromUsage(types.FormatOpenAI, usage))
	}

	if !state.MessageStartSent {
		state.MessageStartSent = true
		state.MessageID = strings.Replace(getString(chunk, "id"), "chatcmpl-", "", 1)
		if state.MessageID == "" {
			state.MessageID = "msg_" + intToString(int(nowMillis()))
		}
		if state.MessageID == "chat" || len(state.MessageID) < 8 {
			extend := getMap(chunk, "extend_fields")
			fallback := getString(extend, "requestId")
			if fallback == "" {
				fallback = getString(extend, "traceId")
			}
			if fallback == "" {
				fallback = "msg_" + intToString(int(nowMillis()))
			}
			state.MessageID = fallback
		}
		state.Model = getString(chunk, "model")
		if state.Model == "" {
			state.Model = ModelFallback
		}
		state.NextBlockIndex = 0
		results = append(results, map[string]any{
			"type": ClaudeEventMessageStart,
			"message": map[string]any{
				"id":            state.MessageID,
				"type":          "message",
				"role":          RoleAssistant,
				"model":         state.Model,
				"content":       []any{},
				"stop_reason":   nil,
				"stop_sequence": nil,
				"usage":         map[string]any{"input_tokens": 0, "output_tokens": 0},
			},
		})
	}

	if reasoningContent := extractReasoningText(delta); reasoningContent != "" {
		stopTextBlock(state, &results)
		if !state.ThinkingBlockStarted {
			state.ThinkingBlockIndex = state.NextBlockIndex
			state.NextBlockIndex++
			state.ThinkingBlockStarted = true
			results = append(results, map[string]any{
				"type":  ClaudeEventContentBlockStart,
				"index": state.ThinkingBlockIndex,
				"content_block": map[string]any{
					"type":     ClaudeBlockThinking,
					"thinking": "",
				},
			})
		}
		results = append(results, map[string]any{
			"type":  ClaudeEventContentBlockDelta,
			"index": state.ThinkingBlockIndex,
			"delta": map[string]any{"type": ClaudeDeltaThinking, "thinking": reasoningContent},
		})
	}

	if textContent := extractTextContent(delta["content"]); textContent != "" {
		stopThinkingBlock(state, &results)
		if !state.TextBlockStarted {
			state.TextBlockIndex = state.NextBlockIndex
			state.NextBlockIndex++
			state.TextBlockStarted = true
			state.TextBlockClosed = false
			results = append(results, map[string]any{
				"type":  ClaudeEventContentBlockStart,
				"index": state.TextBlockIndex,
				"content_block": map[string]any{
					"type": ClaudeBlockText,
					"text": "",
				},
			})
		}
		results = append(results, map[string]any{
			"type":  ClaudeEventContentBlockDelta,
			"index": state.TextBlockIndex,
			"delta": map[string]any{"type": ClaudeDeltaText, "text": textContent},
		})
	}

	toolCalls := getSlice(delta, "tool_calls")
	for _, raw := range toolCalls {
		toolCall := asMap(raw)
		index, ok := getInt(toolCall, "index")
		if !ok {
			index = 0
		}
		id := getString(toolCall, "id")
		if id != "" {
			if _, exists := state.ToolCalls[index]; !exists {
				stopThinkingBlock(state, &results)
				stopTextBlock(state, &results)
				blockIndex := state.NextBlockIndex
				state.NextBlockIndex++
				name := getString(getMap(toolCall, "function"), "name")
				state.ToolCalls[index] = &ToolCallState{ID: id, Name: name, BlockIndex: blockIndex}
				name = strings.TrimPrefix(name, claudeLegacyToolPrefix)
				results = append(results, map[string]any{
					"type":  ClaudeEventContentBlockStart,
					"index": blockIndex,
					"content_block": map[string]any{
						"type":  ClaudeBlockToolUse,
						"id":    id,
						"name":  name,
						"input": map[string]any{},
					},
				})
			}
		}
		if arguments := getString(getMap(toolCall, "function"), "arguments"); arguments != "" {
			if toolInfo := state.ToolCalls[index]; toolInfo != nil {
				state.ToolArgBuffers[index] += arguments
			}
		}
	}

	if finishReason := getString(choice, "finish_reason"); finishReason != "" {
		stopThinkingBlock(state, &results)
		stopTextBlock(state, &results)
		for _, index := range sortedKeys(state.ToolCalls) {
			toolInfo := state.ToolCalls[index]
			if buffered := state.ToolArgBuffers[index]; buffered != "" {
				sanitized := sanitizeToolArgs(toolInfo.Name, buffered)
				results = append(results, map[string]any{
					"type":  ClaudeEventContentBlockDelta,
					"index": toolInfo.BlockIndex,
					"delta": map[string]any{"type": ClaudeDeltaInputJSON, "partial_json": sanitized},
				})
			}
			results = append(results, map[string]any{
				"type":  ClaudeEventContentBlockStop,
				"index": toolInfo.BlockIndex,
			})
		}
		state.FinishReason = finishReason
		finalUsage := state.Usage
		if finalUsage == nil {
			finalUsage = map[string]any{"input_tokens": 0, "output_tokens": 0}
		}
		results = append(results, map[string]any{
			"type":  ClaudeEventMessageDelta,
			"delta": map[string]any{"stop_reason": fromOpenAIFinish(finishReason, "claude")},
			"usage": finalUsage,
		})
		results = append(results, map[string]any{"type": ClaudeEventMessageStop})
	}

	if len(results) == 0 {
		return nil
	}
	return results
}

func flushOpenAIToClaude(state *State) []map[string]any {
	if !state.MessageStartSent || state.FinishReasonSent {
		return nil
	}
	results := []map[string]any{}
	stopThinkingBlock(state, &results)
	stopTextBlock(state, &results)
	for _, index := range sortedKeys(state.ToolCalls) {
		toolInfo := state.ToolCalls[index]
		if buffered := state.ToolArgBuffers[index]; buffered != "" {
			sanitized := sanitizeToolArgs(toolInfo.Name, buffered)
			results = append(results, map[string]any{
				"type":  ClaudeEventContentBlockDelta,
				"index": toolInfo.BlockIndex,
				"delta": map[string]any{"type": ClaudeDeltaInputJSON, "partial_json": sanitized},
			})
		}
		results = append(results, map[string]any{
			"type":  ClaudeEventContentBlockStop,
			"index": toolInfo.BlockIndex,
		})
	}
	finishReason := state.FinishReason
	if finishReason == "" {
		if len(state.ToolCalls) > 0 {
			finishReason = OpenAIFinishToolCalls
		} else {
			finishReason = OpenAIFinishStop
		}
	}
	finalUsage := state.Usage
	if finalUsage == nil {
		finalUsage = map[string]any{"input_tokens": 0, "output_tokens": 0}
	}
	results = append(results, map[string]any{
		"type":  ClaudeEventMessageDelta,
		"delta": map[string]any{"stop_reason": fromOpenAIFinish(finishReason, "claude")},
		"usage": finalUsage,
	})
	results = append(results, map[string]any{"type": ClaudeEventMessageStop})
	state.FinishReasonSent = true
	return results
}
