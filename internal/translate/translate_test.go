package translate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"

	"llmgate/internal/types"
)

func loadFixture(t *testing.T, name string) any {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatalf("decode fixture %s: %v", name, err)
	}
	return value
}

func decodeJSON(t *testing.T, value any) any {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal actual: %v", err)
	}
	var decoded any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal actual: %v", err)
	}
	return decoded
}

var geminiToolIDRe = regexp.MustCompile(`-\d{10,}-(\d+)$`)
var chatcmplIDRe = regexp.MustCompile(`^chatcmpl-\d{10,}$`)
var fallbackCallIDRe = regexp.MustCompile(`^call_(\d+)_\d{10,}$`)

func normalizeID(id string) string {
	if geminiToolIDRe.MatchString(id) {
		return geminiToolIDRe.ReplaceAllString(id, "-<TS>-$1")
	}
	if chatcmplIDRe.MatchString(id) {
		return "chatcmpl-<TS>"
	}
	return fallbackCallIDRe.ReplaceAllString(id, "call_$1_<TS>")
}

func normalizeValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for key, item := range v {
			if key == "created" {
				out[key] = float64(0)
				continue
			}
			if key == "id" {
				if id, ok := item.(string); ok {
					out[key] = normalizeID(id)
					continue
				}
			}
			out[key] = normalizeValue(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = normalizeValue(item)
		}
		return out
	default:
		return value
	}
}

func assertJSONEqual(t *testing.T, actual, expected any) {
	t.Helper()
	got := normalizeValue(decodeJSON(t, actual))
	want := normalizeValue(decodeJSON(t, expected))
	if !reflect.DeepEqual(got, want) {
		gotJSON, _ := json.MarshalIndent(got, "", "  ")
		wantJSON, _ := json.MarshalIndent(want, "", "  ")
		t.Fatalf("JSON mismatch\nactual:\n%s\nexpected:\n%s", gotJSON, wantJSON)
	}
}

func baseBody() map[string]any {
	return map[string]any{
		"messages": []any{
			map[string]any{"role": "system", "content": "You are helpful."},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "What's in this image?"},
				map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64,IMGDATA", "detail": "high"}},
			}},
			map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
				map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": "get_weather", "arguments": `{"city":"NYC"}`}},
			}},
			map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "sunny"},
		},
		"tools": []any{
			map[string]any{"type": "function", "function": map[string]any{
				"name":        "get_weather",
				"description": "Get weather",
				"parameters":  map[string]any{"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []any{"city"}},
			}},
		},
		"temperature": 0.7,
	}
}

func TestGoldenRequestOpenAIToClaude(t *testing.T) {
	translator := New()
	actual, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatClaude, "claude-opus-4-6", baseBody(), true)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, actual, loadFixture(t, "request-openai-claude-full.json"))
}

func TestGoldenRequestOpenAIToClaudeThinking(t *testing.T) {
	translator := New()
	body := map[string]any{
		"messages":         []any{map[string]any{"role": "user", "content": "hi"}},
		"reasoning_effort": "high",
	}
	actual, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatClaude, "claude-opus-4-6", body, true)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, actual, loadFixture(t, "request-openai-claude-thinking.json"))
}

func TestGoldenRequestOpenAIToGemini(t *testing.T) {
	translator := New()
	actual, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatGemini, "gemini-3-pro", baseBody(), true)
	if err != nil {
		t.Fatal(err)
	}
	assertJSONEqual(t, actual, loadFixture(t, "request-openai-gemini-full.json"))
}

func TestTranslateRequestDoesNotMutateBody(t *testing.T) {
	translator := New()
	body := baseBody()
	before := decodeJSON(t, body)
	_, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatClaude, "claude-opus-4-6", body, true)
	if err != nil {
		t.Fatal(err)
	}
	after := decodeJSON(t, body)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("TranslateRequest mutated the caller body")
	}
}

func TestResponsesPromptCacheKeySurvivesOpenAIChat(t *testing.T) {
	translator := New()
	body := map[string]any{
		"model":            "gpt-5",
		"input":            "hello",
		"prompt_cache_key": "conversation-42",
	}
	actual, err := translator.TranslateRequest(types.FormatOpenAIResponses, types.FormatOpenAI, "gpt-5", body, false)
	if err != nil {
		t.Fatal(err)
	}
	if actual["prompt_cache_key"] != "conversation-42" {
		t.Errorf("prompt_cache_key = %v, want conversation-42", actual["prompt_cache_key"])
	}
}

func TestTranslateRequestSameFormatRepairsToolIDs(t *testing.T) {
	translator := New()
	body := map[string]any{
		"messages": []any{
			map[string]any{"role": "assistant", "tool_calls": []any{
				map[string]any{"function": map[string]any{"name": "f", "arguments": `{"a":1}`}},
			}},
			map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "ok"},
		},
	}
	actual, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatOpenAI, "gpt-4o", body, false)
	if err != nil {
		t.Fatal(err)
	}
	messages := actual["messages"].([]any)
	call := messages[0].(map[string]any)["tool_calls"].([]any)[0].(map[string]any)
	if id := call["id"].(string); id == "" {
		t.Fatal("expected generated tool call id")
	}
	if typ := call["type"]; typ != OpenAIBlockFunction {
		t.Fatalf("expected function type, got %v", typ)
	}
}

func runStream(t *testing.T, target, source types.Format, events []map[string]any) []map[string]any {
	t.Helper()
	translator := New()
	state := translator.NewState(source)
	all := []map[string]any{}
	for _, event := range events {
		out, err := translator.TranslateResponse(target, source, event, state)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, out...)
	}
	return all
}

func TestGoldenStreamClaudeToOpenAI(t *testing.T) {
	events := []map[string]any{
		{"type": "message_start", "message": map[string]any{"id": "msg_1", "model": "claude-opus-4-6"}},
		{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "thinking"}},
		{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "thinking_delta", "thinking": "let me think"}},
		{"type": "content_block_stop", "index": 0},
		{"type": "content_block_start", "index": 1, "content_block": map[string]any{"type": "text"}},
		{"type": "content_block_delta", "index": 1, "delta": map[string]any{"type": "text_delta", "text": "Hello"}},
		{"type": "content_block_stop", "index": 1},
		{"type": "content_block_start", "index": 2, "content_block": map[string]any{"type": "tool_use", "id": "tu_1", "name": "get_weather"}},
		{"type": "content_block_delta", "index": 2, "delta": map[string]any{"type": "input_json_delta", "partial_json": `{"city":"NYC"}`}},
		{"type": "content_block_stop", "index": 2},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}, "usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "cache_read_input_tokens": 3}},
		{"type": "message_stop"},
	}
	actual := runStream(t, types.FormatClaude, types.FormatOpenAI, events)
	assertJSONEqual(t, actual, loadFixture(t, "stream-claude-openai.json"))
}

func TestGoldenStreamGeminiToOpenAI(t *testing.T) {
	events := []map[string]any{
		{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": "thinking part", "thought": true}}}}}, "responseId": "resp_1", "modelVersion": "gemini-3-pro"},
		{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": "Answer"}}}}}},
		{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"functionCall": map[string]any{"name": "search", "args": map[string]any{"q": "x"}}}}}}}},
		{"candidates": []any{map[string]any{"finishReason": "STOP"}}, "usageMetadata": map[string]any{"promptTokenCount": 8, "candidatesTokenCount": 4, "thoughtsTokenCount": 2, "totalTokenCount": 14, "cachedContentTokenCount": 1}},
	}
	actual := runStream(t, types.FormatGemini, types.FormatOpenAI, events)
	assertJSONEqual(t, actual, loadFixture(t, "stream-gemini-openai.json"))
}

func TestGoldenStreamGeminiImage(t *testing.T) {
	events := []map[string]any{
		{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"inlineData": map[string]any{"mimeType": "image/png", "data": "BASE64DATA"}}}}}}, "responseId": "resp_2", "modelVersion": "gemini-3-flash-image"},
		{"candidates": []any{map[string]any{"finishReason": "STOP"}}},
	}
	actual := runStream(t, types.FormatGemini, types.FormatOpenAI, events)
	assertJSONEqual(t, actual, loadFixture(t, "stream-gemini-image.json"))
}

func TestGoldenStreamResponsesToOpenAI(t *testing.T) {
	events := []map[string]any{
		{"type": "response.output_text.delta", "delta": "Hello"},
		{"type": "response.reasoning_summary_text.delta", "delta": "thinking"},
		{"type": "response.output_item.added", "item": map[string]any{"type": "function_call", "call_id": "call_1", "name": "get_weather"}},
		{"type": "response.function_call_arguments.delta", "delta": `{"city":"NYC"}`},
		{"type": "response.output_item.done", "item": map[string]any{"type": "function_call"}},
		{"type": "response.completed", "response": map[string]any{"usage": map[string]any{"input_tokens": 10, "output_tokens": 5, "input_tokens_details": map[string]any{"cached_tokens": 3}}}},
	}
	actual := runStream(t, types.FormatOpenAIResponses, types.FormatOpenAI, events)
	assertJSONEqual(t, actual, loadFixture(t, "stream-responses-openai.json"))
}

func TestGoldenStreamResponsesError(t *testing.T) {
	events := []map[string]any{
		{"type": "error", "error": map[string]any{"message": "model_not_found"}},
	}
	actual := runStream(t, types.FormatOpenAIResponses, types.FormatOpenAI, events)
	assertJSONEqual(t, actual, loadFixture(t, "stream-responses-error.json"))
}

func TestStreamOpenAIToClaudeTextThinkingToolUsage(t *testing.T) {
	deltaChunk := func(delta map[string]any) map[string]any {
		return map[string]any{"choices": []any{map[string]any{"index": 0, "delta": delta}}}
	}
	start := func(index int, block map[string]any) map[string]any {
		return map[string]any{"type": "content_block_start", "index": index, "content_block": block}
	}
	stop := func(index int) map[string]any {
		return map[string]any{"type": "content_block_stop", "index": index}
	}
	deltaEvent := func(index int, delta map[string]any) map[string]any {
		return map[string]any{"type": "content_block_delta", "index": index, "delta": delta}
	}
	toolCall := func(arguments string) map[string]any {
		return map[string]any{"index": 0, "function": map[string]any{"arguments": arguments}}
	}

	events := []map[string]any{
		{"id": "chatcmpl-abc12345", "model": "gpt-4o", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"role": "assistant"}}}},
		deltaChunk(map[string]any{"reasoning_content": "think"}),
		deltaChunk(map[string]any{"content": "Hello"}),
		deltaChunk(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_1", "function": map[string]any{"name": "get_weather", "arguments": `{"city":`}}}}),
		deltaChunk(map[string]any{"tool_calls": []any{toolCall(`"NYC"}`)}}),
		{"choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls"}}, "usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5, "prompt_tokens_details": map[string]any{"cached_tokens": 2}}},
	}
	actual := runStream(t, types.FormatOpenAI, types.FormatClaude, events)
	expected := []any{
		map[string]any{"type": "message_start", "message": map[string]any{
			"id": "abc12345", "type": "message", "role": "assistant", "model": "gpt-4o",
			"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
			"usage": map[string]any{"input_tokens": 0, "output_tokens": 0},
		}},
		start(0, map[string]any{"type": "thinking", "thinking": ""}),
		deltaEvent(0, map[string]any{"type": "thinking_delta", "thinking": "think"}),
		stop(0),
		start(1, map[string]any{"type": "text", "text": ""}),
		deltaEvent(1, map[string]any{"type": "text_delta", "text": "Hello"}),
		stop(1),
		start(2, map[string]any{"type": "tool_use", "id": "call_1", "name": "get_weather", "input": map[string]any{}}),
		deltaEvent(2, map[string]any{"type": "input_json_delta", "partial_json": `{"city":"NYC"}`}),
		stop(2),
		map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}, "usage": map[string]any{"input_tokens": 8, "output_tokens": 5, "cache_read_input_tokens": 2}},
		map[string]any{"type": "message_stop"},
	}
	assertJSONEqual(t, actual, expected)
}

func TestStreamOpenAIToResponsesTextAndTool(t *testing.T) {
	translator := New()
	state := translator.NewState(types.FormatOpenAIResponses)
	events := []map[string]any{
		{"id": "chatcmpl-xyz12345", "model": "gpt-4o", "choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "Hi"}}}},
		{"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": "call_1", "function": map[string]any{"name": "f", "arguments": `{"a":1}`}}}}}}},
		{"choices": []any{map[string]any{"index": 0, "finish_reason": "tool_calls"}}},
		{"choices": []any{}, "usage": map[string]any{"prompt_tokens": 3, "completion_tokens": 2, "total_tokens": 5}},
	}
	var all []map[string]any
	for _, event := range events {
		out, err := translator.TranslateResponse(types.FormatOpenAI, types.FormatOpenAIResponses, event, state)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, out...)
	}
	if len(all) == 0 {
		t.Fatal("expected responses events")
	}
	typesSeen := map[string]bool{}
	for _, event := range all {
		eventType, _ := event["event"].(string)
		typesSeen[eventType] = true
		if _, ok := event["data"].(map[string]any); !ok {
			t.Fatalf("event %s missing data payload", eventType)
		}
	}
	for _, want := range []string{ResponsesEventCreated, ResponsesEventInProgress, ResponsesEventOutputTextDelta, ResponsesEventFunctionCallArgsDelta, ResponsesEventFunctionCallArgsDone, ResponsesEventCompleted} {
		if !typesSeen[want] {
			t.Fatalf("missing event %s in %v", want, typesSeen)
		}
	}
	last := all[len(all)-1]["data"].(map[string]any)
	response := last["response"].(map[string]any)
	if response["status"] != "completed" {
		t.Fatalf("expected completed status, got %v", response["status"])
	}
	output := response["output"].([]any)
	if len(output) != 1 {
		t.Fatalf("expected function_call output item, got %d", len(output))
	}
	if output[0].(map[string]any)["type"] != ResponsesItemFunctionCall {
		t.Fatalf("unexpected output item: %v", output[0])
	}
	usage := response["usage"].(map[string]any)
	if usage["total_tokens"] != 5 {
		t.Fatalf("expected total_tokens 5, got %v", usage["total_tokens"])
	}
}

func TestFlushResponsesCompletesPendingTurn(t *testing.T) {
	translator := New()
	state := translator.NewState(types.FormatOpenAIResponses)
	_, err := translator.TranslateResponse(types.FormatOpenAI, types.FormatOpenAIResponses, map[string]any{
		"id": "chatcmpl-abc12345", "model": "gpt-4o",
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "Hi"}, "finish_reason": "stop"}},
	}, state)
	if err != nil {
		t.Fatal(err)
	}
	tail, err := translator.Flush(types.FormatOpenAI, types.FormatOpenAIResponses, state)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, event := range tail {
		if event["event"] == ResponsesEventCompleted {
			found = true
		}
	}
	if !found {
		t.Fatal("expected response.completed on flush")
	}
}

func TestFlushOpenAIToClaudeClosesTurn(t *testing.T) {
	translator := New()
	state := translator.NewState(types.FormatClaude)
	_, err := translator.TranslateResponse(types.FormatOpenAI, types.FormatClaude, map[string]any{
		"id": "chatcmpl-abc12345", "model": "gpt-4o",
		"choices": []any{map[string]any{"index": 0, "delta": map[string]any{"content": "Hi"}}},
	}, state)
	if err != nil {
		t.Fatal(err)
	}
	tail, err := translator.Flush(types.FormatOpenAI, types.FormatClaude, state)
	if err != nil {
		t.Fatal(err)
	}
	var typesSeen []string
	for _, event := range tail {
		typesSeen = append(typesSeen, event["type"].(string))
	}
	want := []string{ClaudeEventContentBlockStop, ClaudeEventMessageDelta, ClaudeEventMessageStop}
	if !reflect.DeepEqual(typesSeen, want) {
		t.Fatalf("flush events = %v, want %v", typesSeen, want)
	}
}
