package translate

import (
	"strings"

	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func toResponsesUsage(usage map[string]any) map[string]any {
	if usage == nil {
		return nil
	}
	hasInput := present(usage, "input_tokens") || present(usage, "prompt_tokens")
	hasOutput := present(usage, "output_tokens") || present(usage, "completion_tokens")
	parsed := tokens.FromUsage(types.FormatOpenAI, usage)
	if !hasInput || !hasOutput || parsed.Prompt+parsed.Completion <= 0 {
		return nil
	}
	return responsesUsageFromTokens(parsed)
}

type responsesEmitter struct {
	events []map[string]any
	state  *State
}

func (e *responsesEmitter) emit(eventType string, data map[string]any) {
	e.state.Seq++
	data["sequence_number"] = e.state.Seq
	e.events = append(e.events, map[string]any{"event": eventType, "data": data})
}

func openaiToOpenAIResponsesResponse(chunk map[string]any, state *State) []map[string]any {
	if chunk == nil {
		return flushResponsesEvents(state)
	}

	if responseUsage := toResponsesUsage(getMap(chunk, "usage")); responseUsage != nil {
		state.ResponsesUsage = responseUsage
	}

	choices := getSlice(chunk, "choices")
	if len(choices) == 0 {
		if state.CompletionPending && state.ResponsesUsage != nil {
			return flushResponsesEvents(state)
		}
		return []map[string]any{}
	}

	emitter := &responsesEmitter{events: []map[string]any{}, state: state}
	choice := asMap(choices[0])
	idx, _ := getInt(choice, "index")
	delta := getMap(choice, "delta")
	if delta == nil {
		delta = map[string]any{}
	}

	if !state.Started {
		state.Started = true
		if id := getString(chunk, "id"); id != "" {
			state.ResponseID = "resp_" + id
		}
		emitter.emit(ResponsesEventCreated, map[string]any{
			"type": ResponsesEventCreated,
			"response": map[string]any{
				"id":         state.ResponseID,
				"object":     "response",
				"created_at": state.Created,
				"status":     "in_progress",
				"background": false,
				"error":      nil,
				"output":     []any{},
			},
		})
		emitter.emit(ResponsesEventInProgress, map[string]any{
			"type": ResponsesEventInProgress,
			"response": map[string]any{
				"id":         state.ResponseID,
				"object":     "response",
				"created_at": state.Created,
				"status":     "in_progress",
			},
		})
	}

	if reasoningText := extractReasoningText(delta); reasoningText != "" {
		startResponsesReasoning(state, emitter, idx)
		emitResponsesReasoningDelta(state, emitter, reasoningText)
	}

	content := ""
	if text, ok := delta["content"].(string); ok {
		content = text
	} else if delta["content"] != nil {
		content = extractTextContent(delta["content"])
	}
	if content != "" {
		if strings.Contains(content, "<think>") {
			state.InThinking = true
			content = strings.Replace(content, "<think>", "", 1)
			startResponsesReasoning(state, emitter, idx)
		}
		if strings.Contains(content, "</think>") {
			parts := strings.Split(content, "</think>")
			thinkPart := parts[0]
			textPart := strings.Join(parts[1:], "</think>")
			if thinkPart != "" {
				emitResponsesReasoningDelta(state, emitter, thinkPart)
			}
			closeResponsesReasoning(state, emitter)
			state.InThinking = false
			content = textPart
		}
		if state.InThinking && content != "" {
			emitResponsesReasoningDelta(state, emitter, content)
			return emitter.events
		}
		if content != "" {
			closeResponsesReasoning(state, emitter)
			emitResponsesTextContent(state, emitter, idx, content)
		}
	}

	if toolCalls := getSlice(delta, "tool_calls"); len(toolCalls) > 0 {
		closeResponsesReasoning(state, emitter)
		closeResponsesMessage(state, emitter, idx)
		for _, raw := range toolCalls {
			emitResponsesToolCall(state, emitter, asMap(raw))
		}
	}

	if finishReason := getString(choice, "finish_reason"); finishReason != "" {
		for _, index := range sortedKeys(state.MsgItemAdded) {
			closeResponsesMessage(state, emitter, index)
		}
		closeResponsesReasoning(state, emitter)
		for _, index := range sortedKeys(state.FuncCallIDs) {
			closeResponsesToolCall(state, emitter, index)
		}
		flushReachesUs := state.UpstreamFormat == "openai"
		if state.ResponsesUsage != nil || !flushReachesUs {
			sendResponsesCompleted(state, emitter)
		} else {
			state.CompletionPending = true
		}
	}

	return emitter.events
}

func startResponsesReasoning(state *State, emitter *responsesEmitter, idx int) {
	if state.ReasoningID != "" {
		return
	}
	state.ReasoningID = "rs_" + state.ResponseID + "_" + intToString(idx)
	state.ReasoningIndex = idx
	emitter.emit(ResponsesEventOutputItemAdded, map[string]any{
		"type":         ResponsesEventOutputItemAdded,
		"output_index": idx,
		"item": map[string]any{
			"id":      state.ReasoningID,
			"type":    ResponsesItemReasoning,
			"summary": []any{},
		},
	})
	emitter.emit(ResponsesEventReasoningSummaryPartAdd, map[string]any{
		"type":          ResponsesEventReasoningSummaryPartAdd,
		"item_id":       state.ReasoningID,
		"output_index":  idx,
		"summary_index": 0,
		"part":          map[string]any{"type": ResponsesItemSummaryText, "text": ""},
	})
	state.ReasoningPartAdded = true
}

func emitResponsesReasoningDelta(state *State, emitter *responsesEmitter, text string) {
	if text == "" {
		return
	}
	state.ReasoningBuf += text
	emitter.emit(ResponsesEventReasoningSummaryTextAdd, map[string]any{
		"type":          ResponsesEventReasoningSummaryTextAdd,
		"item_id":       state.ReasoningID,
		"output_index":  state.ReasoningIndex,
		"summary_index": 0,
		"delta":         text,
	})
}

func closeResponsesReasoning(state *State, emitter *responsesEmitter) {
	if state.ReasoningID == "" || state.ReasoningDone {
		return
	}
	state.ReasoningDone = true
	emitter.emit(ResponsesEventReasoningSummaryTextDone, map[string]any{
		"type":          ResponsesEventReasoningSummaryTextDone,
		"item_id":       state.ReasoningID,
		"output_index":  state.ReasoningIndex,
		"summary_index": 0,
		"text":          state.ReasoningBuf,
	})
	emitter.emit(ResponsesEventReasoningSummaryPartDone, map[string]any{
		"type":          ResponsesEventReasoningSummaryPartDone,
		"item_id":       state.ReasoningID,
		"output_index":  state.ReasoningIndex,
		"summary_index": 0,
		"part":          map[string]any{"type": ResponsesItemSummaryText, "text": state.ReasoningBuf},
	})
	item := map[string]any{
		"id":      state.ReasoningID,
		"type":    ResponsesItemReasoning,
		"summary": []any{map[string]any{"type": ResponsesItemSummaryText, "text": state.ReasoningBuf}},
	}
	emitter.emit(ResponsesEventOutputItemDone, map[string]any{
		"type":         ResponsesEventOutputItemDone,
		"output_index": state.ReasoningIndex,
		"item":         item,
	})
	recordCompletedOutputItem(state, state.ReasoningIndex, item)
}

func responsesMessageID(state *State, idx int) string {
	return "msg_" + state.ResponseID + "_" + intToString(idx)
}

func emitResponsesTextContent(state *State, emitter *responsesEmitter, idx int, content string) {
	msgID := responsesMessageID(state, idx)
	if !state.MsgItemAdded[idx] {
		state.MsgItemAdded[idx] = true
		emitter.emit(ResponsesEventOutputItemAdded, map[string]any{
			"type":         ResponsesEventOutputItemAdded,
			"output_index": idx,
			"item": map[string]any{
				"id":      msgID,
				"type":    ResponsesItemMessage,
				"content": []any{},
				"role":    RoleAssistant,
			},
		})
	}
	if !state.MsgContentAdded[idx] {
		state.MsgContentAdded[idx] = true
		emitter.emit(ResponsesEventContentPartAdded, map[string]any{
			"type":          ResponsesEventContentPartAdded,
			"item_id":       msgID,
			"output_index":  idx,
			"content_index": 0,
			"part":          map[string]any{"type": ResponsesItemOutputText, "annotations": []any{}, "logprobs": []any{}, "text": ""},
		})
	}
	emitter.emit(ResponsesEventOutputTextDelta, map[string]any{
		"type":          ResponsesEventOutputTextDelta,
		"item_id":       msgID,
		"output_index":  idx,
		"content_index": 0,
		"delta":         content,
		"logprobs":      []any{},
	})
	state.MsgTextBuf[idx] += content
}

func closeResponsesMessage(state *State, emitter *responsesEmitter, idx int) {
	if !state.MsgItemAdded[idx] || state.MsgItemDone[idx] {
		return
	}
	state.MsgItemDone[idx] = true
	fullText := state.MsgTextBuf[idx]
	msgID := responsesMessageID(state, idx)
	emitter.emit(ResponsesEventOutputTextDone, map[string]any{
		"type":          ResponsesEventOutputTextDone,
		"item_id":       msgID,
		"output_index":  idx,
		"content_index": 0,
		"text":          fullText,
		"logprobs":      []any{},
	})
	emitter.emit(ResponsesEventContentPartDone, map[string]any{
		"type":          ResponsesEventContentPartDone,
		"item_id":       msgID,
		"output_index":  idx,
		"content_index": 0,
		"part":          map[string]any{"type": ResponsesItemOutputText, "annotations": []any{}, "logprobs": []any{}, "text": fullText},
	})
	item := map[string]any{
		"id":      msgID,
		"type":    ResponsesItemMessage,
		"content": []any{map[string]any{"type": ResponsesItemOutputText, "annotations": []any{}, "logprobs": []any{}, "text": fullText}},
		"role":    RoleAssistant,
	}
	emitter.emit(ResponsesEventOutputItemDone, map[string]any{
		"type":         ResponsesEventOutputItemDone,
		"output_index": idx,
		"item":         item,
	})
	recordCompletedOutputItem(state, idx, item)
}

func isCustomTool(state *State, name string) bool {
	return name != "" && state.CustomToolNames[name]
}

func extractCustomToolInput(argumentsText any) string {
	text, ok := argumentsText.(string)
	if !ok {
		return ""
	}
	parsed := safeParseJSON(text, nil)
	if object := asMap(parsed); object != nil {
		if input, ok := object["input"].(string); ok {
			return input
		}
	}
	return text
}

func emitResponsesToolCall(state *State, emitter *responsesEmitter, toolCall map[string]any) {
	tcIdx, ok := getInt(toolCall, "index")
	if !ok {
		tcIdx = 0
	}
	newCallID := getString(toolCall, "id")
	funcName := getString(getMap(toolCall, "function"), "name")
	if funcName != "" {
		state.FuncNames[tcIdx] = funcName
	}
	if newCallID != "" {
		state.FuncCallIDs[tcIdx] = newCallID
	}
	callID := state.FuncCallIDs[tcIdx]
	name := state.FuncNames[tcIdx]
	if !state.FuncItemAdded[tcIdx] && callID != "" && name != "" {
		state.FuncItemAdded[tcIdx] = true
		custom := isCustomTool(state, name)
		item := map[string]any{
			"call_id": callID,
			"name":    name,
		}
		if custom {
			item["id"] = "ctc_" + callID
			item["type"] = ResponsesItemCustomToolCall
			item["input"] = ""
		} else {
			item["id"] = "fc_" + callID
			item["type"] = ResponsesItemFunctionCall
			item["arguments"] = ""
		}
		emitter.emit(ResponsesEventOutputItemAdded, map[string]any{
			"type":         ResponsesEventOutputItemAdded,
			"output_index": tcIdx,
			"item":         item,
		})
	}
	arguments := getString(getMap(toolCall, "function"), "arguments")
	if arguments == "" {
		return
	}
	refCallID := state.FuncCallIDs[tcIdx]
	if refCallID == "" {
		refCallID = newCallID
	}
	if state.FuncItemAdded[tcIdx] && refCallID != "" && !isCustomTool(state, state.FuncNames[tcIdx]) {
		emitter.emit(ResponsesEventFunctionCallArgsDelta, map[string]any{
			"type":         ResponsesEventFunctionCallArgsDelta,
			"item_id":      "fc_" + refCallID,
			"output_index": tcIdx,
			"delta":        arguments,
		})
	}
	state.FuncArgsBuf[tcIdx] += arguments
}

func closeResponsesToolCall(state *State, emitter *responsesEmitter, idx int) {
	callID := state.FuncCallIDs[idx]
	if callID == "" || state.FuncItemDone[idx] {
		return
	}
	args := state.FuncArgsBuf[idx]
	if args == "" {
		args = "{}"
	}
	custom := isCustomTool(state, state.FuncNames[idx])
	if custom {
		input := extractCustomToolInput(args)
		emitter.emit(ResponsesEventCustomToolInputDelta, map[string]any{
			"type":         ResponsesEventCustomToolInputDelta,
			"item_id":      "ctc_" + callID,
			"output_index": idx,
			"delta":        input,
		})
		emitter.emit(ResponsesEventCustomToolInputDone, map[string]any{
			"type":         ResponsesEventCustomToolInputDone,
			"item_id":      "ctc_" + callID,
			"output_index": idx,
			"input":        input,
		})
	} else {
		emitter.emit(ResponsesEventFunctionCallArgsDone, map[string]any{
			"type":         ResponsesEventFunctionCallArgsDone,
			"item_id":      "fc_" + callID,
			"output_index": idx,
			"arguments":    args,
		})
	}
	prefix := "fc"
	itemType := ResponsesItemFunctionCall
	item := map[string]any{
		"id":      prefix + "_" + callID,
		"type":    itemType,
		"call_id": callID,
		"name":    state.FuncNames[idx],
	}
	if custom {
		item["id"] = "ctc_" + callID
		item["type"] = ResponsesItemCustomToolCall
		item["input"] = extractCustomToolInput(args)
	} else {
		item["arguments"] = args
	}
	emitter.emit(ResponsesEventOutputItemDone, map[string]any{
		"type":         ResponsesEventOutputItemDone,
		"output_index": idx,
		"item":         item,
	})
	recordCompletedOutputItem(state, idx, item)
	state.FuncItemDone[idx] = true
	state.FuncArgsDone[idx] = true
}

func recordCompletedOutputItem(state *State, outputIndex int, item map[string]any) {
	if state.CompletedOutputItems == nil {
		state.CompletedOutputItems = map[int]map[string]any{}
	}
	state.CompletedOutputItems[outputIndex] = item
}

func collectCompletedOutputItems(state *State) []any {
	items := []any{}
	for _, index := range sortedKeys(state.CompletedOutputItems) {
		items = append(items, state.CompletedOutputItems[index])
	}
	return items
}

func sendResponsesCompleted(state *State, emitter *responsesEmitter) {
	if state.CompletedSent {
		return
	}
	state.CompletedSent = true
	response := map[string]any{
		"id":         state.ResponseID,
		"object":     "response",
		"created_at": state.Created,
		"status":     "completed",
		"background": false,
		"error":      nil,
		"output":     collectCompletedOutputItems(state),
	}
	if state.ResponsesUsage != nil {
		response["usage"] = state.ResponsesUsage
	}
	emitter.emit(ResponsesEventCompleted, map[string]any{
		"type":     ResponsesEventCompleted,
		"response": response,
	})
}

func flushResponsesEvents(state *State) []map[string]any {
	if state.CompletedSent {
		return []map[string]any{}
	}
	emitter := &responsesEmitter{events: []map[string]any{}, state: state}
	for _, index := range sortedKeys(state.MsgItemAdded) {
		closeResponsesMessage(state, emitter, index)
	}
	closeResponsesReasoning(state, emitter)
	for _, index := range sortedKeys(state.FuncCallIDs) {
		closeResponsesToolCall(state, emitter, index)
	}
	sendResponsesCompleted(state, emitter)
	return emitter.events
}

func computeResponsesFinishReason(state *State) string {
	if state.ToolCallIndex > 0 || state.CurrentToolCallID != "" {
		return OpenAIFinishToolCalls
	}
	return OpenAIFinishStop
}

func openaiResponsesToOpenAIResponse(chunk map[string]any, state *State) []map[string]any {
	if chunk == nil {
		if state.FinishReasonSent || !state.Started {
			return nil
		}
		finishReason := computeResponsesFinishReason(state)
		state.FinishReasonSent = true
		state.FinishReason = finishReason
		id := state.ChatID
		if id == "" {
			id = "chatcmpl-" + intToString(int(nowMillis()))
		}
		created := state.Created
		if created == 0 {
			created = nowSeconds()
		}
		model := state.Model
		if model == "" {
			model = ModelFallback
		}
		finalChunk := buildChunk(id, created, model, map[string]any{}, finishReason)
		if state.Usage != nil {
			finalChunk["usage"] = state.Usage
		}
		return []map[string]any{finalChunk}
	}

	eventType := getString(chunk, "type")
	if eventType == "" {
		eventType = getString(chunk, "event")
	}
	data := getMap(chunk, "data")
	if data == nil {
		data = chunk
	}

	if !state.Started {
		state.Started = true
		state.ChatID = "chatcmpl-" + intToString(int(nowMillis()))
		state.Created = nowSeconds()
		state.ToolCallIndex = 0
		state.CurrentToolCallID = ""
		if state.RespToolChatIndex == nil {
			state.RespToolChatIndex = map[string]int{}
		}
		if state.RespToolArgsEmitted == nil {
			state.RespToolArgsEmitted = map[int]bool{}
		}
	}

	newChunk := func(delta map[string]any, finishReason any) map[string]any {
		model := state.Model
		if model == "" {
			model = ModelFallback
		}
		return buildChunk(state.ChatID, state.Created, model, delta, finishReason)
	}

	switch eventType {
	case ResponsesEventOutputTextDelta:
		delta := getString(data, "delta")
		if delta == "" {
			return nil
		}
		return []map[string]any{newChunk(map[string]any{"content": delta}, nil)}

	case ResponsesEventOutputTextDone:
		return nil

	case ResponsesEventOutputItemAdded:
		item := getMap(data, "item")
		itemType := getString(item, "type")
		if itemType != ResponsesItemFunctionCall && itemType != ResponsesItemCustomToolCall {
			return nil
		}
		state.CurrentToolCallID = getString(item, "call_id")
		if state.CurrentToolCallID == "" {
			state.CurrentToolCallID = fallbackToolCallID(nil)
		}
		if state.RespToolChatIndex == nil {
			state.RespToolChatIndex = map[string]int{}
		}
		key := getString(item, "id")
		if key == "" {
			key = getString(data, "item_id")
		}
		if key == "" {
			key = state.CurrentToolCallID
		}
		idx, exists := state.RespToolChatIndex[key]
		if !exists {
			idx = state.ToolCallIndex
			state.ToolCallIndex++
			if key != "" {
				state.RespToolChatIndex[key] = idx
			}
		}
		return []map[string]any{newChunk(map[string]any{
			"tool_calls": []any{map[string]any{
				"index": idx,
				"id":    state.CurrentToolCallID,
				"type":  OpenAIBlockFunction,
				"function": map[string]any{
					"name":      getString(item, "name"),
					"arguments": "",
				},
			}},
		}, nil)}

	case ResponsesEventFunctionCallArgsDelta, ResponsesEventCustomToolInputDelta:
		argsDelta := getString(data, "delta")
		if argsDelta == "" {
			return nil
		}
		idx := -1
		if itemID := getString(data, "item_id"); itemID != "" {
			if known, ok := state.RespToolChatIndex[itemID]; ok {
				idx = known
			}
		}
		if idx < 0 {
			idx = state.ToolCallIndex - 1
			if idx < 0 {
				idx = 0
			}
		}
		if state.RespToolArgsEmitted == nil {
			state.RespToolArgsEmitted = map[int]bool{}
		}
		state.RespToolArgsEmitted[idx] = true
		return []map[string]any{newChunk(map[string]any{
			"tool_calls": []any{map[string]any{
				"index":    idx,
				"function": map[string]any{"arguments": argsDelta},
			}},
		}, nil)}

	case ResponsesEventOutputItemDone:
		item := getMap(data, "item")
		itemType := getString(item, "type")
		if itemType != ResponsesItemFunctionCall && itemType != ResponsesItemCustomToolCall {
			return nil
		}
		key := getString(item, "id")
		if key == "" {
			key = getString(data, "item_id")
		}
		idx := -1
		if key != "" {
			if known, ok := state.RespToolChatIndex[key]; ok {
				idx = known
			}
		}
		if idx < 0 {
			idx = state.ToolCallIndex - 1
			if idx < 0 {
				idx = 0
			}
		}
		fullArgs, _ := item["arguments"].(string)
		if fullArgs != "" {
			if state.RespToolArgsEmitted == nil {
				state.RespToolArgsEmitted = map[int]bool{}
			}
			if !state.RespToolArgsEmitted[idx] {
				state.RespToolArgsEmitted[idx] = true
				return []map[string]any{newChunk(map[string]any{
					"tool_calls": []any{map[string]any{
						"index":    idx,
						"function": map[string]any{"arguments": fullArgs},
					}},
				}, nil)}
			}
		}
		return nil

	case ResponsesEventCompleted, ResponsesEventDone:
		response := getMap(data, "response")
		if usage := getMap(response, "usage"); usage != nil {
			state.Usage = tokens.ToOpenAI(tokens.FromUsage(types.FormatOpenAIResponses, usage))
		}
		if state.FinishReasonSent {
			return nil
		}
		finishReason := computeResponsesFinishReason(state)
		state.FinishReasonSent = true
		state.FinishReason = finishReason
		finalChunk := newChunk(map[string]any{}, finishReason)
		if state.Usage != nil {
			finalChunk["usage"] = state.Usage
		}
		return []map[string]any{finalChunk}

	case ResponsesEventError, ResponsesEventFailed:
		if state.FinishReasonSent {
			return nil
		}
		errValue := getMap(data, "error")
		if errValue == nil {
			errValue = getMap(getMap(data, "response"), "error")
		}
		if errValue == nil {
			return nil
		}
		state.Error = errValue
		state.FinishReasonSent = true
		message := getString(errValue, "message")
		if message == "" {
			message = marshalString(errValue)
		}
		id := state.ChatID
		if id == "" {
			id = "chatcmpl-" + intToString(int(nowMillis()))
		}
		created := state.Created
		if created == 0 {
			created = nowSeconds()
		}
		model := state.Model
		if model == "" {
			model = ModelFallback
		}
		return []map[string]any{buildChunk(id, created, model, map[string]any{
			"content": "[Error] " + message,
		}, OpenAIFinishStop)}

	case ResponsesEventReasoningSummaryTextAdd:
		delta := getString(data, "delta")
		if delta == "" {
			return nil
		}
		return []map[string]any{newChunk(reasoningDelta(delta), nil)}
	}

	return nil
}
