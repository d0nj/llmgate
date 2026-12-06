package tokens

import (
	"encoding/json"
	"reflect"
	"testing"

	"llmgate/internal/types"
)

func TestFromPayload(t *testing.T) {
	tests := []struct {
		name    string
		format  types.Format
		payload map[string]any
		want    Usage
	}{
		{
			name:   "openai",
			format: types.FormatOpenAI,
			payload: map[string]any{
				"usage": map[string]any{
					"prompt_tokens":         120,
					"completion_tokens":     30,
					"total_tokens":          150,
					"prompt_tokens_details": map[string]any{"cached_tokens": 40},
				},
			},
			want: Usage{Prompt: 120, Completion: 30, Cached: 40, Total: 150},
		},
		{
			name:   "claude",
			format: types.FormatClaude,
			payload: map[string]any{
				"usage": map[string]any{
					"input_tokens":                8,
					"output_tokens":               5,
					"cache_read_input_tokens":     2,
					"cache_creation_input_tokens": 3,
				},
			},
			want: Usage{Prompt: 13, Completion: 5, Cached: 2, CacheWrite: 3},
		},
		{
			name:   "gemini",
			format: types.FormatGemini,
			payload: map[string]any{
				"usageMetadata": map[string]any{
					"promptTokenCount":        8,
					"candidatesTokenCount":    4,
					"thoughtsTokenCount":      2,
					"cachedContentTokenCount": 1,
					"totalTokenCount":         14,
				},
			},
			want: Usage{Prompt: 8, Completion: 6, Cached: 1, Reasoning: 2, Total: 14},
		},
		{
			name:   "responses top level",
			format: types.FormatOpenAIResponses,
			payload: map[string]any{
				"usage": map[string]any{
					"input_tokens":          90,
					"output_tokens":         12,
					"total_tokens":          102,
					"input_tokens_details":  map[string]any{"cached_tokens": 15},
					"output_tokens_details": map[string]any{"reasoning_tokens": 4},
				},
			},
			want: Usage{Prompt: 90, Completion: 12, Cached: 15, Reasoning: 4, Total: 102},
		},
		{
			name:   "responses nested",
			format: types.FormatOpenAIResponses,
			payload: map[string]any{
				"response": map[string]any{
					"usage": map[string]any{
						"input_tokens":         70,
						"output_tokens":        9,
						"input_tokens_details": map[string]any{"cached_tokens": 11},
					},
				},
			},
			want: Usage{Prompt: 70, Completion: 9, Cached: 11},
		},
		{
			name:   "responses wrapped",
			format: types.FormatOpenAIResponses,
			payload: map[string]any{
				"event": "response.completed",
				"data": map[string]any{
					"type": "response.completed",
					"response": map[string]any{
						"usage": map[string]any{
							"input_tokens":  55,
							"output_tokens": 6,
							"total_tokens":  61,
						},
					},
				},
			},
			want: Usage{Prompt: 55, Completion: 6, Total: 61},
		},
		{
			name:   "claude message start",
			format: types.FormatClaude,
			payload: map[string]any{
				"type": "message_start",
				"message": map[string]any{
					"usage": map[string]any{
						"input_tokens":            8,
						"cache_read_input_tokens": 3,
					},
				},
			},
			want: Usage{Prompt: 11, Cached: 3},
		},
		{
			name:   "no usage",
			format: types.FormatOpenAI,
			payload: map[string]any{
				"choices": []any{},
			},
			want: Usage{},
		},
		{
			name:   "unknown format",
			format: types.Format("unknown"),
			payload: map[string]any{
				"usage": map[string]any{"prompt_tokens": 5, "completion_tokens": 1},
			},
			want: Usage{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FromPayload(tt.format, tt.payload)
			if got != tt.want {
				t.Fatalf("FromPayload() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestFromUsageNumberForms(t *testing.T) {
	raw := map[string]any{
		"prompt_tokens":     json.Number("11"),
		"completion_tokens": int64(7),
		"total_tokens":      json.Number("18"),
		"prompt_tokens_details": map[string]any{
			"cached_tokens": float64(3),
		},
	}
	got := FromUsage(types.FormatOpenAI, raw)
	want := Usage{Prompt: 11, Completion: 7, Cached: 3, Total: 18}
	if got != want {
		t.Fatalf("FromUsage() = %+v, want %+v", got, want)
	}
}

func TestFromUsageIgnoresMalformedNumbers(t *testing.T) {
	raw := map[string]any{
		"prompt_tokens":     json.Number("not-a-number"),
		"completion_tokens": json.Number("NaN"),
	}
	if got := FromUsage(types.FormatOpenAI, raw); got != (Usage{}) {
		t.Fatalf("FromUsage() = %+v, want zero tokens", got)
	}

	raw = map[string]any{
		"prompt_tokens":     -5,
		"completion_tokens": -2,
		"prompt_tokens_details": map[string]any{
			"cached_tokens": -1,
		},
	}
	if got := FromUsage(types.FormatOpenAI, raw); got != (Usage{}) {
		t.Fatalf("FromUsage() = %+v, want zero tokens", got)
	}
}

func TestFromUsageOpenAIFallbackFields(t *testing.T) {
	raw := map[string]any{
		"input_tokens":          11,
		"output_tokens":         7,
		"total_tokens":          18,
		"input_tokens_details":  map[string]any{"cached_tokens": 3, "cache_creation_tokens": 4},
		"output_tokens_details": map[string]any{"reasoning_tokens": 2},
	}
	got := FromUsage(types.FormatOpenAI, raw)
	wantUsage := Usage{Prompt: 11, Completion: 7, Cached: 3, CacheWrite: 4, Reasoning: 2, Total: 18}
	if got != wantUsage {
		t.Fatalf("FromUsage() = %+v, want %+v", got, wantUsage)
	}
	want := map[string]any{
		"prompt_tokens":     11,
		"completion_tokens": 7,
		"total_tokens":      18,
		"prompt_tokens_details": map[string]any{
			"cached_tokens":         3,
			"cache_creation_tokens": 4,
		},
		"completion_tokens_details": map[string]any{"reasoning_tokens": 2},
	}
	if mapped := ToOpenAI(got); !reflect.DeepEqual(mapped, want) {
		t.Fatalf("ToOpenAI() = %+v, want %+v", mapped, want)
	}
}

func TestGeminiToOpenAI(t *testing.T) {
	usage := FromPayload(types.FormatGemini, map[string]any{
		"usageMetadata": map[string]any{
			"promptTokenCount":        8,
			"candidatesTokenCount":    4,
			"thoughtsTokenCount":      2,
			"cachedContentTokenCount": 1,
			"totalTokenCount":         14,
		},
	})
	wantUsage := Usage{Prompt: 8, Completion: 6, Cached: 1, Reasoning: 2, Total: 14}
	if usage != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", usage, wantUsage)
	}
	want := map[string]any{
		"prompt_tokens":         8,
		"completion_tokens":     6,
		"total_tokens":          14,
		"prompt_tokens_details": map[string]any{"cached_tokens": 1},
		"completion_tokens_details": map[string]any{
			"reasoning_tokens": 2,
		},
	}
	if got := ToOpenAI(usage); !reflect.DeepEqual(got, want) {
		t.Fatalf("ToOpenAI() = %+v, want %+v", got, want)
	}
}

func TestClaudeToOpenAI(t *testing.T) {
	usage := FromPayload(types.FormatClaude, map[string]any{
		"usage": map[string]any{
			"input_tokens":                8,
			"output_tokens":               5,
			"cache_read_input_tokens":     2,
			"cache_creation_input_tokens": 3,
		},
	})
	wantUsage := Usage{Prompt: 13, Completion: 5, Cached: 2, CacheWrite: 3}
	if usage != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", usage, wantUsage)
	}
	want := map[string]any{
		"prompt_tokens":     13,
		"completion_tokens": 5,
		"total_tokens":      18,
		"prompt_tokens_details": map[string]any{
			"cached_tokens":         2,
			"cache_creation_tokens": 3,
		},
	}
	if got := ToOpenAI(usage); !reflect.DeepEqual(got, want) {
		t.Fatalf("ToOpenAI() = %+v, want %+v", got, want)
	}
}

func TestOpenAIToOpenAIPreservesUsage(t *testing.T) {
	usage := FromPayload(types.FormatOpenAI, map[string]any{
		"usage": map[string]any{
			"prompt_tokens":             120,
			"completion_tokens":         30,
			"total_tokens":              150,
			"prompt_tokens_details":     map[string]any{"cached_tokens": 40},
			"completion_tokens_details": map[string]any{"reasoning_tokens": 7},
		},
	})
	wantUsage := Usage{Prompt: 120, Completion: 30, Cached: 40, Reasoning: 7, Total: 150}
	if usage != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", usage, wantUsage)
	}
	want := map[string]any{
		"prompt_tokens":         120,
		"completion_tokens":     30,
		"total_tokens":          150,
		"prompt_tokens_details": map[string]any{"cached_tokens": 40},
		"completion_tokens_details": map[string]any{
			"reasoning_tokens": 7,
		},
	}
	if got := ToOpenAI(usage); !reflect.DeepEqual(got, want) {
		t.Fatalf("ToOpenAI() = %+v, want %+v", got, want)
	}
}

func TestResponsesToOpenAIPreservesUsage(t *testing.T) {
	usage := FromPayload(types.FormatOpenAIResponses, map[string]any{
		"usage": map[string]any{
			"input_tokens":          90,
			"output_tokens":         12,
			"total_tokens":          102,
			"input_tokens_details":  map[string]any{"cached_tokens": 15},
			"output_tokens_details": map[string]any{"reasoning_tokens": 4},
		},
	})
	wantUsage := Usage{Prompt: 90, Completion: 12, Cached: 15, Reasoning: 4, Total: 102}
	if usage != wantUsage {
		t.Fatalf("FromPayload() = %+v, want %+v", usage, wantUsage)
	}
	want := map[string]any{
		"prompt_tokens":         90,
		"completion_tokens":     12,
		"total_tokens":          102,
		"prompt_tokens_details": map[string]any{"cached_tokens": 15},
		"completion_tokens_details": map[string]any{
			"reasoning_tokens": 4,
		},
	}
	if got := ToOpenAI(usage); !reflect.DeepEqual(got, want) {
		t.Fatalf("ToOpenAI() = %+v, want %+v", got, want)
	}
}

func TestEstimatePrompt(t *testing.T) {
	body := map[string]any{
		"model": "gpt-4o",
		"messages": []any{
			map[string]any{"role": "system", "content": "You are a helpful assistant."},
			map[string]any{"role": "user", "content": "Summarize the following document in five bullet points."},
		},
	}
	got := EstimatePrompt(body)
	if got <= 0 {
		t.Fatalf("EstimatePrompt() = %d, want > 0", got)
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	want := len(encoded) / 4
	if got != want {
		t.Fatalf("EstimatePrompt() = %d, want %d", got, want)
	}
	if EstimatePrompt(nil) < 1 {
		t.Fatal("EstimatePrompt(nil) < 1")
	}
	if EstimatePrompt(map[string]any{}) != 1 {
		t.Fatalf("EstimatePrompt(empty) = %d, want 1", EstimatePrompt(map[string]any{}))
	}
}

func TestAccumulatorOpenAI(t *testing.T) {
	accumulator := NewAccumulator(types.FormatOpenAI)
	accumulator.Observe(map[string]any{
		"choices": []any{
			map[string]any{"delta": map[string]any{"content": "Hello "}},
			map[string]any{"delta": map[string]any{"reasoning_content": "think"}},
			map[string]any{"delta": map[string]any{"tool_calls": []any{
				map[string]any{"function": map[string]any{"arguments": `{"a":1}`}},
			}}},
		},
	})
	accumulator.Observe(map[string]any{
		"choices": []any{map[string]any{"delta": map[string]any{"content": "world"}}},
	})
	accumulator.Observe(map[string]any{
		"choices": []any{},
		"usage": map[string]any{
			"prompt_tokens":         12,
			"completion_tokens":     4,
			"total_tokens":          16,
			"prompt_tokens_details": map[string]any{"cached_tokens": 3},
		},
	})
	got := accumulator.Result(500)
	want := Usage{Prompt: 12, Completion: 4, Cached: 3, Total: 16}
	if got != want {
		t.Fatalf("Result() = %+v, want %+v", got, want)
	}
}

func TestAccumulatorClaude(t *testing.T) {
	accumulator := NewAccumulator(types.FormatClaude)
	accumulator.Observe(map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"usage": map[string]any{
				"input_tokens":                8,
				"output_tokens":               0,
				"cache_read_input_tokens":     2,
				"cache_creation_input_tokens": 3,
			},
		},
	})
	accumulator.Observe(map[string]any{
		"type":  "content_block_delta",
		"delta": map[string]any{"type": "text_delta", "text": "hello"},
	})
	accumulator.Observe(map[string]any{
		"type":  "content_block_delta",
		"delta": map[string]any{"type": "thinking_delta", "thinking": "plan"},
	})
	accumulator.Observe(map[string]any{
		"type":  "content_block_delta",
		"delta": map[string]any{"type": "input_json_delta", "partial_json": `{"a":1}`},
	})
	accumulator.Observe(map[string]any{
		"type":  "message_delta",
		"usage": map[string]any{"output_tokens": 5},
	})
	got := accumulator.Result(999)
	want := Usage{Prompt: 13, Completion: 5, Cached: 2, CacheWrite: 3, Total: 18}
	if got != want {
		t.Fatalf("Result() = %+v, want %+v", got, want)
	}
}

func TestAccumulatorGemini(t *testing.T) {
	accumulator := NewAccumulator(types.FormatGemini)
	accumulator.Observe(map[string]any{
		"candidates": []any{
			map[string]any{"content": map[string]any{"parts": []any{
				map[string]any{"text": "Hello "},
			}}},
		},
		"usageMetadata": map[string]any{
			"promptTokenCount":     8,
			"candidatesTokenCount": 2,
		},
	})
	accumulator.Observe(map[string]any{
		"candidates": []any{
			map[string]any{"content": map[string]any{"parts": []any{
				map[string]any{"text": "world"},
				map[string]any{"text": "hidden", "thought": true},
				map[string]any{"inlineData": map[string]any{"data": "aGVsbG8="}},
			}}},
		},
		"usageMetadata": map[string]any{
			"promptTokenCount":        8,
			"candidatesTokenCount":    4,
			"thoughtsTokenCount":      2,
			"cachedContentTokenCount": 1,
			"totalTokenCount":         14,
		},
	})
	got := accumulator.Result(800)
	want := Usage{Prompt: 8, Completion: 6, Cached: 1, Reasoning: 2, Total: 14}
	if got != want {
		t.Fatalf("Result() = %+v, want %+v", got, want)
	}
}

func TestAccumulatorResponses(t *testing.T) {
	accumulator := NewAccumulator(types.FormatOpenAIResponses)
	accumulator.Observe(map[string]any{
		"type":  "response.output_text.delta",
		"delta": "hello",
	})
	accumulator.Observe(map[string]any{
		"event": "response.reasoning_summary_text.delta",
		"data":  map[string]any{"delta": "why"},
	})
	accumulator.Observe(map[string]any{
		"type":  "response.function_call_arguments.delta",
		"delta": `{"a":1}`,
	})
	accumulator.Observe(map[string]any{
		"type": "response.output_item.added",
		"item": map[string]any{"type": "message"},
	})
	accumulator.Observe(map[string]any{
		"type": "response.completed",
		"response": map[string]any{
			"usage": map[string]any{
				"input_tokens":          20,
				"output_tokens":         5,
				"total_tokens":          25,
				"input_tokens_details":  map[string]any{"cached_tokens": 4},
				"output_tokens_details": map[string]any{"reasoning_tokens": 2},
			},
		},
	})
	got := accumulator.Result(700)
	want := Usage{Prompt: 20, Completion: 5, Cached: 4, Reasoning: 2, Total: 25}
	if got != want {
		t.Fatalf("Result() = %+v, want %+v", got, want)
	}
}

func TestAccumulatorEstimatesCompletionFromBytes(t *testing.T) {
	accumulator := NewAccumulator(types.FormatOpenAI)
	accumulator.Observe(map[string]any{
		"choices": []any{
			map[string]any{"delta": map[string]any{"content": "12345678"}},
		},
	})
	got := accumulator.Result(42)
	want := Usage{Prompt: 42, Completion: 2, Total: 44, Estimated: true}
	if got != want {
		t.Fatalf("Result() = %+v, want %+v", got, want)
	}
}

func TestAccumulatorPromptOnlyEstimate(t *testing.T) {
	accumulator := NewAccumulator(types.FormatClaude)
	accumulator.Observe(map[string]any{
		"type":  "message_delta",
		"usage": map[string]any{"output_tokens": 7},
	})
	got := accumulator.Result(33)
	want := Usage{Prompt: 33, Completion: 7, Total: 40, Estimated: true}
	if got != want {
		t.Fatalf("Result() = %+v, want %+v", got, want)
	}
}

func TestAccumulatorNoUsageOrBytes(t *testing.T) {
	accumulator := NewAccumulator(types.FormatOpenAI)
	got := accumulator.Result(0)
	if got.Prompt != 0 || got.Completion != 0 || got.Cached != 0 || got.Total != 0 {
		t.Fatalf("Result() = %+v, want zero tokens", got)
	}
	if got.Prompt < 0 || got.Completion < 0 || got.Cached < 0 {
		t.Fatalf("Result() = %+v, has negative values", got)
	}
}
