package translate

import (
	"testing"

	"llmgate/internal/types"
)

func TestRoundTripClaudeOpenAIClaude(t *testing.T) {
	translator := New()
	claudeBody := map[string]any{
		"model":       "claude-opus-4-6",
		"max_tokens":  1024,
		"temperature": 0.2,
		"system":      []any{map[string]any{"type": "text", "text": "sys"}},
		"messages": []any{
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "text", "text": "hi"},
				map[string]any{"type": "image", "source": map[string]any{"type": "base64", "media_type": "image/png", "data": "IMG"}},
			}},
			map[string]any{"role": "assistant", "content": []any{
				map[string]any{"type": "text", "text": "ok"},
				map[string]any{"type": "tool_use", "id": "tu_1", "name": "f", "input": map[string]any{"a": 1}},
			}},
			map[string]any{"role": "user", "content": []any{
				map[string]any{"type": "tool_result", "tool_use_id": "tu_1", "content": "res"},
			}},
		},
		"tools": []any{map[string]any{
			"name":         "f",
			"description":  "d",
			"input_schema": map[string]any{"type": "object", "properties": map[string]any{"a": map[string]any{"type": "number"}}},
		}},
	}

	openaiBody, err := translator.TranslateRequest(types.FormatClaude, types.FormatOpenAI, "claude-opus-4-6", claudeBody, false)
	if err != nil {
		t.Fatal(err)
	}
	messages := openaiBody["messages"].([]any)
	if role := messages[0].(map[string]any)["role"]; role != RoleSystem {
		t.Fatalf("expected system first, got %v", role)
	}
	userContent := messages[1].(map[string]any)["content"].([]any)
	if len(userContent) != 2 {
		t.Fatalf("expected text + image parts, got %v", userContent)
	}
	image := userContent[1].(map[string]any)
	if image["type"] != OpenAIBlockImageURL || image["image_url"].(map[string]any)["url"] != "data:image/png;base64,IMG" {
		t.Fatalf("unexpected image part: %v", image)
	}
	assistant := messages[2].(map[string]any)
	calls := assistant["tool_calls"].([]any)
	if calls[0].(map[string]any)["id"] != "tu_1" {
		t.Fatalf("unexpected tool call: %v", calls[0])
	}

	back, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatClaude, "claude-opus-4-6", openaiBody, false)
	if err != nil {
		t.Fatal(err)
	}
	system := back["system"].([]any)
	if len(system) != 2 || system[1].(map[string]any)["text"] != "sys" {
		t.Fatalf("expected Claude Code prompt + user system, got %v", system)
	}
	roundTrip := back["messages"].([]any)
	if len(roundTrip) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(roundTrip))
	}
	roundTripUser := roundTrip[0].(map[string]any)["content"].([]any)
	if roundTripUser[1].(map[string]any)["type"] != ClaudeBlockImage {
		t.Fatalf("image lost in round trip: %v", roundTripUser)
	}
	var roundTripCall map[string]any
	for _, rawBlock := range roundTrip[1].(map[string]any)["content"].([]any) {
		block := rawBlock.(map[string]any)
		if block["type"] == ClaudeBlockToolUse {
			roundTripCall = block
		}
	}
	if roundTripCall == nil || roundTripCall["id"] != "tu_1" || roundTripCall["name"] != "f" {
		t.Fatalf("tool_use lost in round trip: %v", roundTrip[1])
	}
	roundTripResult := roundTrip[2].(map[string]any)["content"].([]any)[0].(map[string]any)
	if roundTripResult["type"] != ClaudeBlockToolResult || roundTripResult["tool_use_id"] != "tu_1" || roundTripResult["content"] != "res" {
		t.Fatalf("tool_result lost in round trip: %v", roundTripResult)
	}
	if models := back["model"]; models != "claude-opus-4-6" {
		t.Fatalf("model lost: %v", models)
	}
}

func TestRoundTripResponsesOpenAIResponses(t *testing.T) {
	translator := New()
	responsesBody := map[string]any{
		"model":        "gpt-5",
		"instructions": "sys",
		"input": []any{
			map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "hi"}}},
			map[string]any{"type": "function_call", "call_id": "call_1", "name": "f", "arguments": `{"x":1}`},
			map[string]any{"type": "function_call_output", "call_id": "call_1", "output": "ok"},
		},
		"tools": []any{map[string]any{
			"type":        "function",
			"name":        "f",
			"description": "d",
			"parameters":  map[string]any{"type": "object", "properties": map[string]any{"x": map[string]any{"type": "number"}}},
		}},
	}

	openaiBody, err := translator.TranslateRequest(types.FormatOpenAIResponses, types.FormatOpenAI, "gpt-5", responsesBody, false)
	if err != nil {
		t.Fatal(err)
	}
	messages := openaiBody["messages"].([]any)
	if len(messages) != 4 {
		t.Fatalf("expected system/user/assistant/tool, got %d", len(messages))
	}
	if messages[0].(map[string]any)["role"] != RoleSystem {
		t.Fatal("instructions not converted to system message")
	}
	assistant := messages[2].(map[string]any)
	call := assistant["tool_calls"].([]any)[0].(map[string]any)
	if call["id"] != "call_1" || call["function"].(map[string]any)["arguments"] != `{"x":1}` {
		t.Fatalf("unexpected tool call: %v", call)
	}
	if messages[3].(map[string]any)["role"] != RoleTool {
		t.Fatal("function_call_output not converted to tool message")
	}

	back, err := translator.TranslateRequest(types.FormatOpenAI, types.FormatOpenAIResponses, "gpt-5", openaiBody, false)
	if err != nil {
		t.Fatal(err)
	}
	if back["instructions"] != "sys" {
		t.Fatalf("instructions lost: %v", back["instructions"])
	}
	input := back["input"].([]any)
	if len(input) != 3 {
		t.Fatalf("expected 3 input items, got %d: %v", len(input), input)
	}
	if input[0].(map[string]any)["type"] != ResponsesItemMessage {
		t.Fatalf("message item lost: %v", input[0])
	}
	roundTripCall := input[1].(map[string]any)
	if roundTripCall["type"] != ResponsesItemFunctionCall || roundTripCall["call_id"] != "call_1" || roundTripCall["arguments"] != `{"x":1}` {
		t.Fatalf("function_call lost: %v", roundTripCall)
	}
	roundTripOutput := input[2].(map[string]any)
	if roundTripOutput["type"] != ResponsesItemFunctionCallOut || roundTripOutput["call_id"] != "call_1" || roundTripOutput["output"] != "ok" {
		t.Fatalf("function_call_output lost: %v", roundTripOutput)
	}
}
