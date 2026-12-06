package translate

import (
	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func createOpenAIChunkFromClaude(state *State, delta map[string]any, finishReason any) map[string]any {
	return buildChunk("chatcmpl-"+state.MessageID, nowSeconds(), state.Model, delta, finishReason)
}

func claudeToOpenAIResponse(chunk map[string]any, state *State) []map[string]any {
	if chunk == nil {
		return nil
	}
	results := []map[string]any{}
	event := getString(chunk, "type")

	switch event {
	case ClaudeEventMessageStart:
		message := getMap(chunk, "message")
		state.MessageID = getString(message, "id")
		if state.MessageID == "" {
			state.MessageID = "msg_" + intToString(int(nowMillis()))
		}
		state.Model = getString(message, "model")
		state.ToolCallIndex = 0
		state.Started = true
		if usage := getMap(message, "usage"); usage != nil {
			state.Usage = tokens.ToOpenAI(tokens.FromUsage(types.FormatClaude, usage))
		}
		results = append(results, createOpenAIChunkFromClaude(state, map[string]any{"role": RoleAssistant}, nil))

	case ClaudeEventContentBlockStart:
		block := getMap(chunk, "content_block")
		blockType := getString(block, "type")
		index, _ := getInt(chunk, "index")
		if blockType == ClaudeBlockServerToolUse {
			state.ServerToolBlockIndex = index
			break
		}
		if blockType == ClaudeBlockText {
			state.TextBlockStarted = true
		} else if blockType == ClaudeBlockToolUse {
			toolCallIndex := state.ToolCallIndex
			state.ToolCallIndex++
			toolName := getString(block, "name")
			if mapped, ok := state.ToolNameMap[toolName]; ok {
				toolName = mapped
			}
			state.ToolCalls[index] = &ToolCallState{
				ID:            getString(block, "id"),
				Name:          toolName,
				ToolCallIndex: toolCallIndex,
			}
			function := map[string]any{"name": toolName, "arguments": ""}
			state.ToolCalls[index].Function = function
			results = append(results, createOpenAIChunkFromClaude(state, map[string]any{
				"tool_calls": []any{map[string]any{
					"index":    toolCallIndex,
					"id":       block["id"],
					"type":     OpenAIBlockFunction,
					"function": function,
				}},
			}, nil))
		}

	case ClaudeEventContentBlockDelta:
		index, _ := getInt(chunk, "index")
		if index == state.ServerToolBlockIndex {
			break
		}
		delta := getMap(chunk, "delta")
		switch getString(delta, "type") {
		case ClaudeDeltaText:
			if text := getString(delta, "text"); text != "" {
				results = append(results, createOpenAIChunkFromClaude(state, map[string]any{"content": text}, nil))
			}
		case ClaudeDeltaThinking:
			if thinking := getString(delta, "thinking"); thinking != "" {
				results = append(results, createOpenAIChunkFromClaude(state, reasoningDelta(thinking), nil))
			}
		case ClaudeDeltaInputJSON:
			partial := getString(delta, "partial_json")
			if partial == "" {
				break
			}
			toolCall := state.ToolCalls[index]
			if toolCall != nil {
				toolCall.Arguments += partial
				if toolCall.Function != nil {
					toolCall.Function["arguments"] = toolCall.Arguments
				}
				results = append(results, createOpenAIChunkFromClaude(state, map[string]any{
					"tool_calls": []any{map[string]any{
						"index": toolCall.ToolCallIndex,
						"id":    toolCall.ID,
						"function": map[string]any{
							"arguments": partial,
						},
					}},
				}, nil))
			}
		}

	case ClaudeEventContentBlockStop:
		index, _ := getInt(chunk, "index")
		if index == state.ServerToolBlockIndex {
			state.ServerToolBlockIndex = -1
			break
		}
		state.TextBlockStarted = false
		state.ThinkingBlockStarted = false

	case ClaudeEventMessageDelta:
		if usage := getMap(chunk, "usage"); usage != nil {
			prev := tokens.FromUsage(types.FormatOpenAI, state.Usage)
			prevInput := prev.Prompt - prev.Cached - prev.CacheWrite
			if prevInput < 0 {
				prevInput = 0
			}
			inputTokens := intValueDefault(usage, "input_tokens", prevInput)
			outputTokens := intValueDefault(usage, "output_tokens", prev.Completion)
			cacheReadTokens := intValueDefault(usage, "cache_read_input_tokens", prev.Cached)
			cacheCreationTokens := intValueDefault(usage, "cache_creation_input_tokens", prev.CacheWrite)
			state.Usage = tokens.ToOpenAI(tokens.FromUsage(types.FormatClaude, map[string]any{
				"input_tokens":                inputTokens,
				"output_tokens":               outputTokens,
				"cache_read_input_tokens":     cacheReadTokens,
				"cache_creation_input_tokens": cacheCreationTokens,
			}))
		}

		delta := getMap(chunk, "delta")
		stopReason := getString(delta, "stop_reason")
		if stopReason == "" {
			break
		}
		state.FinishReason = toOpenAIFinish(stopReason, "claude")
		if stopReason == ClaudeStopRefusal {
			if explanation := getString(getMap(delta, "stop_details"), "explanation"); explanation != "" {
				results = append(results, createOpenAIChunkFromClaude(state, map[string]any{"content": explanation}, nil))
			}
		}
		finalChunk := createOpenAIChunkFromClaude(state, map[string]any{}, state.FinishReason)
		if state.Usage != nil {
			finalChunk["usage"] = state.Usage
		}
		results = append(results, finalChunk)
		state.FinishReasonSent = true

	case ClaudeEventMessageStop:
		if !state.FinishReasonSent {
			finishReason := state.FinishReason
			if finishReason == "" {
				if len(state.ToolCalls) > 0 {
					finishReason = OpenAIFinishToolCalls
				} else {
					finishReason = OpenAIFinishStop
				}
			}
			finalChunk := createOpenAIChunkFromClaude(state, map[string]any{}, finishReason)
			if state.Usage != nil {
				finalChunk["usage"] = state.Usage
			}
			results = append(results, finalChunk)
			state.FinishReasonSent = true
		}
	}

	return results
}

func intValue(m map[string]any, key string) int {
	value, ok := asFloat(m[key])
	if !ok {
		return 0
	}
	return int(value)
}

func intValueDefault(m map[string]any, key string, fallback int) int {
	value, ok := asFloat(m[key])
	if !ok {
		return fallback
	}
	return int(value)
}

func flushClaudeToOpenAI(state *State) []map[string]any {
	if !state.Started || state.FinishReasonSent {
		return nil
	}
	finishReason := state.FinishReason
	if finishReason == "" {
		if len(state.ToolCalls) > 0 {
			finishReason = OpenAIFinishToolCalls
		} else {
			finishReason = OpenAIFinishStop
		}
	}
	finalChunk := createOpenAIChunkFromClaude(state, map[string]any{}, finishReason)
	if state.Usage != nil {
		finalChunk["usage"] = state.Usage
	}
	state.FinishReasonSent = true
	return []map[string]any{finalChunk}
}
