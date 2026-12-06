package translate

import (
	"testing"

	"llmgate/internal/types"
)

func TestNonStreamOpenAICompletionToClaudeMessage(t *testing.T) {
	translator := New()
	body := map[string]any{
		"id":     "chatcmpl-abc",
		"model":  "gpt-4o",
		"object": "chat.completion",
		"choices": []any{map[string]any{
			"index": 0,
			"message": map[string]any{
				"role":              "assistant",
				"content":           "hi",
				"reasoning_content": "think",
				"tool_calls": []any{map[string]any{
					"id":       "call_1",
					"type":     "function",
					"function": map[string]any{"name": "f", "arguments": `{"a":1}`},
				}},
			},
			"finish_reason": "tool_calls",
		}},
		"usage": map[string]any{
			"prompt_tokens":         7,
			"completion_tokens":     3,
			"total_tokens":          10,
			"prompt_tokens_details": map[string]any{"cached_tokens": 2},
		},
	}
	actual, err := translator.TranslateJSON(types.FormatOpenAI, types.FormatClaude, body)
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]any{
		"id":            "abc",
		"type":          "message",
		"role":          "assistant",
		"model":         "gpt-4o",
		"stop_reason":   "tool_use",
		"stop_sequence": nil,
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "think"},
			map[string]any{"type": "text", "text": "hi"},
			map[string]any{"type": "tool_use", "id": "call_1", "name": "f", "input": map[string]any{"a": 1}},
		},
		"usage": map[string]any{
			"input_tokens":            5,
			"output_tokens":           3,
			"cache_read_input_tokens": 2,
		},
	}
	assertJSONEqual(t, actual, expected)
}

func TestNonStreamOpenAICompletionToResponses(t *testing.T) {
	translator := New()
	body := map[string]any{
		"id":      "chatcmpl-abc",
		"model":   "gpt-4o",
		"created": 123,
		"choices": []any{map[string]any{
			"index": 0,
			"message": map[string]any{
				"role":    "assistant",
				"content": "hi",
				"tool_calls": []any{map[string]any{
					"id":       "call_1",
					"type":     "function",
					"function": map[string]any{"name": "f", "arguments": `{"a":1}`},
				}},
			},
			"finish_reason": "tool_calls",
		}},
		"usage": map[string]any{"prompt_tokens": 7, "completion_tokens": 3, "total_tokens": 10},
	}
	actual, err := translator.TranslateJSON(types.FormatOpenAI, types.FormatOpenAIResponses, body)
	if err != nil {
		t.Fatal(err)
	}
	if actual["id"] != "resp_abc" || actual["object"] != "response" || actual["status"] != "tool_calls" {
		t.Fatalf("unexpected response envelope: %v", actual)
	}
	output := actual["output"].([]any)
	if len(output) != 2 {
		t.Fatalf("expected message + function_call, got %v", output)
	}
	message := output[0].(map[string]any)
	if message["type"] != ResponsesItemMessage {
		t.Fatalf("unexpected message item: %v", message)
	}
	call := output[1].(map[string]any)
	if call["type"] != ResponsesItemFunctionCall || call["call_id"] != "call_1" || call["id"] != "fc_call_1" {
		t.Fatalf("unexpected function_call item: %v", call)
	}
	usage := actual["usage"].(map[string]any)
	if usage["input_tokens"] != 7 || usage["output_tokens"] != 3 || usage["total_tokens"] != 10 {
		t.Fatalf("unexpected usage: %v", usage)
	}
}

func TestNonStreamClaudeMessageToOpenAI(t *testing.T) {
	translator := New()
	body := map[string]any{
		"id":          "msg_1",
		"model":       "claude-opus-4-6",
		"stop_reason": "tool_use",
		"content": []any{
			map[string]any{"type": "thinking", "thinking": "think"},
			map[string]any{"type": "text", "text": "hi"},
			map[string]any{"type": "tool_use", "id": "tu_1", "name": "f", "input": map[string]any{"a": 1}},
		},
		"usage": map[string]any{
			"input_tokens":                8,
			"output_tokens":               5,
			"cache_read_input_tokens":     2,
			"cache_creation_input_tokens": 3,
		},
	}
	actual, err := translator.TranslateJSON(types.FormatClaude, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	if actual["object"] != "chat.completion" {
		t.Fatalf("unexpected object: %v", actual["object"])
	}
	choice := actual["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != "tool_calls" {
		t.Fatalf("unexpected finish reason: %v", choice["finish_reason"])
	}
	message := choice["message"].(map[string]any)
	if message["content"] != "hi" || message["reasoning_content"] != "think" {
		t.Fatalf("unexpected message: %v", message)
	}
	call := message["tool_calls"].([]any)[0].(map[string]any)
	if call["id"] != "tu_1" || call["function"].(map[string]any)["arguments"] != `{"a":1}` {
		t.Fatalf("unexpected tool call: %v", call)
	}
	usage := actual["usage"].(map[string]any)
	if usage["prompt_tokens"] != 13 || usage["completion_tokens"] != 5 || usage["total_tokens"] != 18 {
		t.Fatalf("unexpected usage: %v", usage)
	}
	promptDetails := usage["prompt_tokens_details"].(map[string]any)
	if promptDetails["cached_tokens"] != 2 || promptDetails["cache_creation_tokens"] != 3 {
		t.Fatalf("unexpected cached tokens: %v", promptDetails)
	}
}

func TestNonStreamGeminiResponseToOpenAI(t *testing.T) {
	translator := New()
	body := map[string]any{
		"responseId":   "resp_1",
		"modelVersion": "gemini-3-pro",
		"candidates": []any{map[string]any{
			"content": map[string]any{"parts": []any{
				map[string]any{"text": "think", "thought": true},
				map[string]any{"text": "Answer"},
				map[string]any{"functionCall": map[string]any{"name": "search", "args": map[string]any{"q": "x"}}},
			}},
			"finishReason": "STOP",
		}},
		"usageMetadata": map[string]any{"promptTokenCount": 8, "candidatesTokenCount": 4, "thoughtsTokenCount": 2, "cachedContentTokenCount": 1, "totalTokenCount": 14},
	}
	actual, err := translator.TranslateJSON(types.FormatGemini, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	choice := actual["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != "tool_calls" {
		t.Fatalf("unexpected finish reason: %v", choice["finish_reason"])
	}
	message := choice["message"].(map[string]any)
	if message["content"] != "Answer" || message["reasoning_content"] != "think" {
		t.Fatalf("unexpected message: %v", message)
	}
	call := message["tool_calls"].([]any)[0].(map[string]any)
	if call["function"].(map[string]any)["name"] != "search" {
		t.Fatalf("unexpected tool call: %v", call)
	}
	usage := actual["usage"].(map[string]any)
	if usage["prompt_tokens"] != 8 || usage["completion_tokens"] != 6 || usage["total_tokens"] != 14 {
		t.Fatalf("unexpected usage: %v", usage)
	}
	details := usage["completion_tokens_details"].(map[string]any)
	if details["reasoning_tokens"] != 2 {
		t.Fatalf("unexpected reasoning tokens: %v", details)
	}
	promptDetails := usage["prompt_tokens_details"].(map[string]any)
	if promptDetails["cached_tokens"] != 1 {
		t.Fatalf("unexpected cached tokens: %v", promptDetails)
	}
}

func TestNonStreamResponsesBodyToOpenAI(t *testing.T) {
	translator := New()
	body := map[string]any{
		"id":         "resp_1",
		"model":      "gpt-5",
		"created_at": 123,
		"status":     "completed",
		"output": []any{
			map[string]any{"type": "reasoning", "summary": []any{map[string]any{"type": "summary_text", "text": "think"}}},
			map[string]any{"type": "message", "role": "assistant", "content": []any{map[string]any{"type": "output_text", "text": "hi"}}},
			map[string]any{"type": "function_call", "call_id": "call_1", "name": "f", "arguments": `{"a":1}`},
		},
		"usage": map[string]any{"input_tokens": 5, "output_tokens": 2, "total_tokens": 7},
	}
	actual, err := translator.TranslateJSON(types.FormatOpenAIResponses, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	choice := actual["choices"].([]any)[0].(map[string]any)
	if choice["finish_reason"] != "tool_calls" {
		t.Fatalf("unexpected finish reason: %v", choice["finish_reason"])
	}
	message := choice["message"].(map[string]any)
	if message["content"] != "hi" || message["reasoning_content"] != "think" {
		t.Fatalf("unexpected message: %v", message)
	}
	call := message["tool_calls"].([]any)[0].(map[string]any)
	if call["id"] != "call_1" || call["function"].(map[string]any)["arguments"] != `{"a":1}` {
		t.Fatalf("unexpected tool call: %v", call)
	}
}

func TestNonStreamPassthroughWhenClaudeTargetReturnsOpenAIBody(t *testing.T) {
	translator := New()
	body := map[string]any{
		"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "hi"}, "finish_reason": "stop"}},
	}
	actual, err := translator.TranslateJSON(types.FormatClaude, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := actual["choices"]; !ok {
		t.Fatalf("expected OpenAI body to pass through, got %v", actual)
	}
}
