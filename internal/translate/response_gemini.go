package translate

import (
	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func geminiChunkMeta(state *State) (string, int64, string) {
	return "chatcmpl-" + state.MessageID, nowSeconds(), state.Model
}

func emitGeminiFunctionCall(functionCall map[string]any, state *State, signature string) map[string]any {
	rawName := getString(functionCall, "name")
	fcName := rawName
	if mapped, ok := state.ToolNameMap[rawName]; ok {
		fcName = mapped
	}
	fcArgs := defaultIfNil(functionCall["args"], map[string]any{})
	toolCallIndex := state.FunctionIndex
	state.FunctionIndex++
	callID := getString(functionCall, "id")
	if callID == "" {
		callID = fcName + "-" + intToString(int(nowMillis())) + "-" + intToString(toolCallIndex)
	}
	state.GeminiToolCallCount++
	id, created, model := geminiChunkMeta(state)
	return buildChunk(id, created, model, map[string]any{
		"tool_calls": []any{map[string]any{
			"id":    callID,
			"index": toolCallIndex,
			"type":  OpenAIBlockFunction,
			"function": map[string]any{
				"name":      fcName,
				"arguments": marshalString(fcArgs),
			},
		}},
	}, nil)
}

func geminiToOpenAIResponse(chunk map[string]any, state *State) []map[string]any {
	if chunk == nil {
		return nil
	}
	response := getMap(chunk, "response")
	if response == nil {
		response = chunk
	}
	candidates := getSlice(response, "candidates")
	if len(candidates) == 0 {
		return nil
	}
	results := []map[string]any{}
	candidate := asMap(candidates[0])
	content := getMap(candidate, "content")

	if state.MessageID == "" {
		state.MessageID = getString(response, "responseId")
		if state.MessageID == "" {
			state.MessageID = "msg_" + intToString(int(nowMillis()))
		}
		if modelVersion := getString(response, "modelVersion"); modelVersion != "" {
			state.Model = modelVersion
		} else if state.Model == "" {
			state.Model = "gemini"
		}
		state.FunctionIndex = 0
		state.GeminiToolCallCount = 0
		id, created, model := geminiChunkMeta(state)
		results = append(results, buildChunk(id, created, model, map[string]any{"role": RoleAssistant}, nil))
	}

	if content != nil {
		for _, rawPart := range getSlice(content, "parts") {
			part := asMap(rawPart)
			if part == nil {
				continue
			}
			thoughtSignature := getString(part, "thoughtSignature")
			if thoughtSignature == "" {
				thoughtSignature = getString(part, "thought_signature")
			}
			if thoughtSignature != "" {
				state.PendingThoughtSignature = thoughtSignature
			}
			isThought := getBool(part, "thought")

			if thoughtSignature != "" {
				hasTextContent := false
				if text, ok := part["text"].(string); ok && text != "" {
					hasTextContent = true
				}
				hasFunctionCall := getMap(part, "functionCall") != nil
				if !hasTextContent && !hasFunctionCall {
					continue
				}
				if hasTextContent {
					id, created, model := geminiChunkMeta(state)
					delta := map[string]any{"content": part["text"]}
					if isThought {
						delta = reasoningDelta(part["text"].(string))
					}
					results = append(results, buildChunk(id, created, model, delta, nil))
				}
				if hasFunctionCall {
					results = append(results, emitGeminiFunctionCall(getMap(part, "functionCall"), state, thoughtSignature))
					state.PendingThoughtSignature = ""
				}
				continue
			}

			if text, ok := part["text"].(string); ok && text != "" {
				id, created, model := geminiChunkMeta(state)
				delta := map[string]any{"content": text}
				if isThought {
					delta = reasoningDelta(text)
				}
				results = append(results, buildChunk(id, created, model, delta, nil))
			}

			if functionCall := getMap(part, "functionCall"); functionCall != nil {
				signature := state.PendingThoughtSignature
				results = append(results, emitGeminiFunctionCall(functionCall, state, signature))
				state.PendingThoughtSignature = ""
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
				id, created, model := geminiChunkMeta(state)
				results = append(results, buildChunk(id, created, model, map[string]any{
					"images": []any{map[string]any{
						"type":      OpenAIBlockImageURL,
						"image_url": map[string]any{"url": encodeDataURI(mimeType, data)},
					}},
				}, nil))
			}
		}
	}

	usageMeta := getMap(response, "usageMetadata")
	if usageMeta == nil {
		usageMeta = getMap(chunk, "usageMetadata")
	}
	if usageMeta != nil {
		state.Usage = tokens.ToOpenAI(tokens.FromUsage(types.FormatGemini, usageMeta))
	}

	if finishReason := getString(candidate, "finishReason"); finishReason != "" {
		mapped := toOpenAIFinish(finishReason, "gemini")
		if mapped == OpenAIFinishStop && state.GeminiToolCallCount > 0 {
			mapped = OpenAIFinishToolCalls
		}
		id, created, model := geminiChunkMeta(state)
		finalChunk := buildChunk(id, created, model, map[string]any{}, mapped)
		if state.Usage != nil {
			finalChunk["usage"] = state.Usage
		}
		results = append(results, finalChunk)
		state.FinishReason = mapped
	}

	return results
}

func flushGeminiToOpenAI(state *State) []map[string]any {
	if state.MessageID == "" || state.FinishReason != "" {
		return nil
	}
	finishReason := OpenAIFinishStop
	if state.GeminiToolCallCount > 0 {
		finishReason = OpenAIFinishToolCalls
	}
	id, created, model := geminiChunkMeta(state)
	finalChunk := buildChunk(id, created, model, map[string]any{}, finishReason)
	if state.Usage != nil {
		finalChunk["usage"] = state.Usage
	}
	state.FinishReason = finishReason
	return []map[string]any{finalChunk}
}
