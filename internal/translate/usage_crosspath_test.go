package translate

import (
	"reflect"
	"testing"

	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func TestCrossPathGeminiUsage(t *testing.T) {
	rawUsage := map[string]any{
		"promptTokenCount":        8,
		"candidatesTokenCount":    4,
		"thoughtsTokenCount":      2,
		"cachedContentTokenCount": 1,
		"totalTokenCount":         14,
	}
	parsed := tokens.FromPayload(types.FormatGemini, map[string]any{"usageMetadata": rawUsage})
	wantUsage := tokens.Usage{Prompt: 8, Completion: 6, Cached: 1, Reasoning: 2, Total: 14}
	if parsed != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", parsed, wantUsage)
	}

	body := map[string]any{
		"responseId":   "resp_1",
		"modelVersion": "gemini-3-pro",
		"candidates": []any{map[string]any{
			"content":      map[string]any{"parts": []any{map[string]any{"text": "Answer"}}},
			"finishReason": "STOP",
		}},
		"usageMetadata": rawUsage,
	}
	actual, err := New().TranslateJSON(types.FormatGemini, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	usage := actual["usage"].(map[string]any)
	if want := tokens.ToOpenAI(wantUsage); !reflect.DeepEqual(usage, want) {
		t.Fatalf("TranslateJSON usage = %+v, want %+v", usage, want)
	}
}

func TestCrossPathClaudeUsage(t *testing.T) {
	rawUsage := map[string]any{
		"input_tokens":                8,
		"output_tokens":               5,
		"cache_read_input_tokens":     2,
		"cache_creation_input_tokens": 3,
	}
	parsed := tokens.FromPayload(types.FormatClaude, map[string]any{"usage": rawUsage})
	wantUsage := tokens.Usage{Prompt: 13, Completion: 5, Cached: 2, CacheWrite: 3}
	if parsed != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", parsed, wantUsage)
	}

	body := map[string]any{
		"id":          "msg_1",
		"model":       "claude-opus-4-6",
		"stop_reason": "end_turn",
		"content":     []any{map[string]any{"type": "text", "text": "hi"}},
		"usage":       rawUsage,
	}
	actual, err := New().TranslateJSON(types.FormatClaude, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	usage := actual["usage"].(map[string]any)
	if want := tokens.ToOpenAI(wantUsage); !reflect.DeepEqual(usage, want) {
		t.Fatalf("TranslateJSON usage = %+v, want %+v", usage, want)
	}
}

func TestToResponsesUsageFallsBackToOpenAIFields(t *testing.T) {
	raw := map[string]any{
		"input_tokens":          11,
		"output_tokens":         7,
		"total_tokens":          18,
		"input_tokens_details":  map[string]any{"cached_tokens": 3},
		"output_tokens_details": map[string]any{"reasoning_tokens": 2},
	}
	want := map[string]any{
		"input_tokens":          11,
		"output_tokens":         7,
		"total_tokens":          18,
		"input_tokens_details":  map[string]any{"cached_tokens": 3},
		"output_tokens_details": map[string]any{"reasoning_tokens": 2},
	}
	if got := toResponsesUsage(raw); !reflect.DeepEqual(got, want) {
		t.Fatalf("toResponsesUsage() = %+v, want %+v", got, want)
	}
}

func TestCrossPathResponsesUsage(t *testing.T) {
	rawUsage := map[string]any{
		"input_tokens":          90,
		"output_tokens":         12,
		"total_tokens":          102,
		"input_tokens_details":  map[string]any{"cached_tokens": 15},
		"output_tokens_details": map[string]any{"reasoning_tokens": 4},
	}
	parsed := tokens.FromPayload(types.FormatOpenAIResponses, map[string]any{"usage": rawUsage})
	wantUsage := tokens.Usage{Prompt: 90, Completion: 12, Cached: 15, Reasoning: 4, Total: 102}
	if parsed != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", parsed, wantUsage)
	}

	body := map[string]any{
		"id":     "resp_1",
		"model":  "gpt-5",
		"status": "completed",
		"output": []any{map[string]any{
			"type":    "message",
			"role":    "assistant",
			"content": []any{map[string]any{"type": "output_text", "text": "hi"}},
		}},
		"usage": rawUsage,
	}
	actual, err := New().TranslateJSON(types.FormatOpenAIResponses, types.FormatOpenAI, body)
	if err != nil {
		t.Fatal(err)
	}
	usage := actual["usage"].(map[string]any)
	if want := tokens.ToOpenAI(wantUsage); !reflect.DeepEqual(usage, want) {
		t.Fatalf("TranslateJSON usage = %+v, want %+v", usage, want)
	}
}
