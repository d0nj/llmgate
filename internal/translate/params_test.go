package translate

import (
	"reflect"
	"testing"
)

func TestOpenAIToClaudeParams(t *testing.T) {
	body := map[string]any{
		"messages":              []any{map[string]any{"role": "user", "content": "hi"}},
		"max_completion_tokens": 2048,
		"top_p":                 0.8,
		"top_k":                 40,
		"stop":                  "END",
		"user":                  "user-123",
		"parallel_tool_calls":   false,
		"tool_choice":           "auto",
		"presence_penalty":      0.5,
		"frequency_penalty":     0.2,
		"response_format":       map[string]any{"type": "json_object"},
	}

	result := openaiToClaudeRequest("claude-sonnet-4", body, false)
	if got := result["max_tokens"]; got != 2048 {
		t.Errorf("max_tokens = %v", got)
	}
	if got := result["top_p"]; got != 0.8 {
		t.Errorf("top_p = %v", got)
	}
	if got := result["top_k"]; got != 40 {
		t.Errorf("top_k = %v", got)
	}
	if got := result["stop_sequences"]; !reflect.DeepEqual(got, []any{"END"}) {
		t.Errorf("stop_sequences = %v", got)
	}
	if got := getString(getMap(result, "metadata"), "user_id"); got != "user-123" {
		t.Errorf("metadata.user_id = %q", got)
	}
	choice := getMap(result, "tool_choice")
	if getString(choice, "type") != "auto" || choice["disable_parallel_tool_use"] != true {
		t.Errorf("tool_choice = %v", choice)
	}
	for _, key := range []string{"presence_penalty", "frequency_penalty"} {
		if present(result, key) {
			t.Errorf("%s should not be forwarded to Claude", key)
		}
	}
}

func TestDeveloperRoleBecomesSystem(t *testing.T) {
	body := map[string]any{
		"messages": []any{
			map[string]any{"role": "developer", "content": "be precise"},
			map[string]any{"role": "user", "content": "hi"},
		},
	}
	claude := openaiToClaudeRequest("claude-sonnet-4", body, false)
	system := getSlice(claude, "system")
	if len(system) == 0 {
		t.Fatal("claude system prompt missing developer message")
	}
	found := false
	for _, raw := range system {
		if text := getString(asMap(raw), "text"); text == "be precise" {
			found = true
		}
	}
	if !found {
		t.Errorf("claude system = %v", system)
	}
	for _, raw := range getSlice(claude, "messages") {
		if getString(asMap(raw), "role") == RoleDeveloper {
			t.Error("developer role leaked into claude messages")
		}
	}

	gemini := openaiToGeminiRequest("gemini-2.5-pro", body, false)
	if got := extractGeminiText(gemini["systemInstruction"]); got != "be precise" {
		t.Errorf("gemini systemInstruction = %q", got)
	}
	for _, raw := range getSlice(gemini, "contents") {
		if getString(asMap(raw), "role") == RoleDeveloper {
			t.Error("developer role leaked into gemini contents")
		}
	}
}

func TestOpenAIToClaudeToolChoiceNone(t *testing.T) {
	result := openaiToClaudeRequest("claude-sonnet-4", map[string]any{
		"messages":    []any{map[string]any{"role": "user", "content": "hi"}},
		"tool_choice": "none",
	}, false)
	choice := getMap(result, "tool_choice")
	if getString(choice, "type") != "none" {
		t.Errorf("tool_choice = %v", choice)
	}
}

func TestClaudeToOpenAIParams(t *testing.T) {
	body := map[string]any{
		"messages":       []any{map[string]any{"role": "user", "content": "hi"}},
		"max_tokens":     1024,
		"top_p":          0.7,
		"stop_sequences": []any{"END", "STOP"},
		"metadata":       map[string]any{"user_id": "user-123"},
		"tool_choice":    map[string]any{"type": "auto", "disable_parallel_tool_use": true},
		"output_format": map[string]any{
			"type":   "json_schema",
			"schema": map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}},
		},
	}
	result := claudeToOpenAIRequest("gpt-4o", body, false)
	if got := result["top_p"]; got != 0.7 {
		t.Errorf("top_p = %v", got)
	}
	if got := result["stop"]; !reflect.DeepEqual(got, []any{"END", "STOP"}) {
		t.Errorf("stop = %v", got)
	}
	if got := result["user"]; got != "user-123" {
		t.Errorf("user = %v", got)
	}
	if got := result["parallel_tool_calls"]; got != false {
		t.Errorf("parallel_tool_calls = %v", got)
	}
	format := getMap(result, "response_format")
	if getString(format, "type") != "json_schema" {
		t.Errorf("response_format = %v", format)
	}
	if got := getString(getMap(format, "json_schema"), "name"); got != "structured_output" {
		t.Errorf("response_format name = %q", got)
	}
}

func TestOpenAIToGeminiParams(t *testing.T) {
	body := map[string]any{
		"messages":          []any{map[string]any{"role": "user", "content": "hi"}},
		"max_tokens":        512,
		"stop":              []any{"END"},
		"seed":              42,
		"n":                 2,
		"presence_penalty":  0.3,
		"frequency_penalty": 0.4,
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name": "answer",
				"schema": map[string]any{
					"type":                 "object",
					"properties":           map[string]any{"name": map[string]any{"type": "string"}},
					"additionalProperties": false,
				},
			},
		},
		"tool_choice": map[string]any{"type": "function", "function": map[string]any{"name": "lookup"}},
	}
	result := openaiToGeminiRequest("gemini-2.5-pro", body, false)
	config := getMap(result, "generationConfig")
	if got := config["maxOutputTokens"]; got != 512 {
		t.Errorf("maxOutputTokens = %v", got)
	}
	if got := config["stopSequences"]; !reflect.DeepEqual(got, []any{"END"}) {
		t.Errorf("stopSequences = %v", got)
	}
	if got := config["seed"]; got != 42 {
		t.Errorf("seed = %v", got)
	}
	if got := config["candidateCount"]; got != 2 {
		t.Errorf("candidateCount = %v", got)
	}
	if got := config["presencePenalty"]; got != 0.3 {
		t.Errorf("presencePenalty = %v", got)
	}
	if got := config["frequencyPenalty"]; got != 0.4 {
		t.Errorf("frequencyPenalty = %v", got)
	}
	if got := config["responseMimeType"]; got != "application/json" {
		t.Errorf("responseMimeType = %v", got)
	}
	schema := getMap(config, "responseSchema")
	if present(schema, "additionalProperties") {
		t.Errorf("additionalProperties should be stripped: %v", schema)
	}
	calling := getMap(getMap(result, "toolConfig"), "functionCallingConfig")
	if getString(calling, "mode") != "ANY" {
		t.Errorf("toolConfig = %v", calling)
	}
	if got := getSlice(calling, "allowedFunctionNames"); !reflect.DeepEqual(got, []any{"lookup"}) {
		t.Errorf("allowedFunctionNames = %v", got)
	}
}

func TestGeminiToOpenAIParams(t *testing.T) {
	body := map[string]any{
		"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "hi"}}}},
		"generationConfig": map[string]any{
			"maxOutputTokens":  256,
			"stopSequences":    []any{"END"},
			"seed":             7,
			"candidateCount":   3,
			"presencePenalty":  0.1,
			"frequencyPenalty": 0.2,
			"responseMimeType": "application/json",
			"responseSchema":   map[string]any{"type": "object", "properties": map[string]any{"name": map[string]any{"type": "string"}}},
		},
		"toolConfig": map[string]any{
			"functionCallingConfig": map[string]any{"mode": "ANY", "allowedFunctionNames": []any{"lookup"}},
		},
	}
	result := geminiToOpenAIRequest("gpt-4o", body, false)
	if got := result["max_tokens"]; got != 256 {
		t.Errorf("max_tokens = %v", got)
	}
	if got := result["stop"]; !reflect.DeepEqual(got, []any{"END"}) {
		t.Errorf("stop = %v", got)
	}
	if got := result["seed"]; got != 7 {
		t.Errorf("seed = %v", got)
	}
	if got := result["n"]; got != 3 {
		t.Errorf("n = %v", got)
	}
	if got := result["presence_penalty"]; got != 0.1 {
		t.Errorf("presence_penalty = %v", got)
	}
	if got := result["frequency_penalty"]; got != 0.2 {
		t.Errorf("frequency_penalty = %v", got)
	}
	format := getMap(result, "response_format")
	if getString(format, "type") != "json_schema" {
		t.Errorf("response_format = %v", format)
	}
	choice := getMap(result, "tool_choice")
	if getString(choice, "type") != "function" {
		t.Errorf("tool_choice = %v", choice)
	}
	if got := getString(getMap(choice, "function"), "name"); got != "lookup" {
		t.Errorf("tool_choice name = %q", got)
	}
}

func TestChatToResponsesParams(t *testing.T) {
	longUser := "user-1234567890123456789012345678901234567890123456789012345678901234567890"
	body := map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "hi"}},
		"response_format": map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "answer",
				"schema": map[string]any{"type": "object"},
				"strict": true,
			},
		},
		"tool_choice":         map[string]any{"type": "function", "function": map[string]any{"name": "lookup"}},
		"parallel_tool_calls": false,
		"metadata":            map[string]any{"trace": "abc"},
		"user":                longUser,
		"verbosity":           "low",
		"stream_options":      map[string]any{"include_usage": true},
	}
	result := openaiToOpenAIResponsesRequest("gpt-5", body, true)
	text := getMap(result, "text")
	format := getMap(text, "format")
	if getString(format, "type") != "json_schema" || getString(format, "name") != "answer" {
		t.Errorf("text.format = %v", format)
	}
	if getString(text, "verbosity") != "low" {
		t.Errorf("text.verbosity = %v", text["verbosity"])
	}
	choice := getMap(result, "tool_choice")
	if getString(choice, "type") != "function" || getString(choice, "name") != "lookup" {
		t.Errorf("tool_choice = %v", choice)
	}
	if got := result["parallel_tool_calls"]; got != false {
		t.Errorf("parallel_tool_calls = %v", got)
	}
	if got := getString(getMap(result, "metadata"), "trace"); got != "abc" {
		t.Errorf("metadata.trace = %q", got)
	}
	if got := len(getString(result, "user")); got != 64 {
		t.Errorf("user length = %d, want 64", got)
	}
	if !present(result, "stream_options") {
		t.Error("stream_options missing")
	}
}

func TestResponsesToChatParams(t *testing.T) {
	body := map[string]any{
		"input": []any{map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "hi"}}}},
		"text": map[string]any{
			"format": map[string]any{
				"type":   "json_schema",
				"name":   "answer",
				"schema": map[string]any{"type": "object"},
				"strict": true,
			},
		},
		"tool_choice":          map[string]any{"type": "function", "name": "lookup"},
		"parallel_tool_calls":  false,
		"metadata":             map[string]any{"trace": "abc"},
		"user":                 "user-123",
		"truncation":           "auto",
		"previous_response_id": "resp_1",
		"store":                true,
		"include":              []any{"reasoning.encrypted_content"},
		"background":           true,
		"max_tool_calls":       4,
	}
	result := openaiResponsesToOpenAIRequest("gpt-4o", body, false)
	format := getMap(result, "response_format")
	if getString(format, "type") != "json_schema" {
		t.Errorf("response_format = %v", format)
	}
	choice := getMap(result, "tool_choice")
	if got := getString(getMap(choice, "function"), "name"); got != "lookup" {
		t.Errorf("tool_choice = %v", choice)
	}
	if got := result["parallel_tool_calls"]; got != false {
		t.Errorf("parallel_tool_calls = %v", got)
	}
	if got := getString(getMap(result, "metadata"), "trace"); got != "abc" {
		t.Errorf("metadata.trace = %q", got)
	}
	if got := result["user"]; got != "user-123" {
		t.Errorf("user = %v", got)
	}
	for _, key := range []string{"text", "truncation", "previous_response_id", "store", "include", "background", "max_tool_calls"} {
		if present(result, key) {
			t.Errorf("%s should be dropped", key)
		}
	}
}
