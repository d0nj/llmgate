package executor

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"
)

const maxMergedTools = 1024

var (
	maxMergedBytes      = 64 << 20
	errResponseTooLarge = errors.New("executor: response too large")
)

type streamToolCall struct {
	index     int
	id        string
	name      string
	arguments strings.Builder
}

func ReadOpenAIStream(r io.Reader) (map[string]any, error) {
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)

	var content, reasoning strings.Builder
	var id, model, finish string
	var created any
	var usage map[string]any
	tools := map[int]*streamToolCall{}
	chunks := 0
	merged := 0
	overLimit := func(size int) bool {
		merged += size
		return merged > maxMergedBytes
	}

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		if payload == "[DONE]" {
			break
		}

		var chunk map[string]any
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		chunks++

		if id == "" {
			id, _ = chunk["id"].(string)
		}
		if created == nil {
			created = chunk["created"]
		}
		if model == "" {
			model, _ = chunk["model"].(string)
		}
		if value, ok := chunk["usage"].(map[string]any); ok {
			usage = value
		}

		choices, _ := chunk["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		choice, _ := choices[0].(map[string]any)
		if choice == nil {
			continue
		}
		if value, ok := choice["finish_reason"].(string); ok && value != "" {
			finish = value
		}
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			continue
		}

		if value, ok := delta["content"].(string); ok {
			if overLimit(len(value)) {
				return nil, errResponseTooLarge
			}
			content.WriteString(value)
		}
		if value, ok := delta["reasoning_content"].(string); ok && value != "" {
			if overLimit(len(value)) {
				return nil, errResponseTooLarge
			}
			reasoning.WriteString(value)
		} else if value, ok := delta["reasoning"].(string); ok {
			if overLimit(len(value)) {
				return nil, errResponseTooLarge
			}
			reasoning.WriteString(value)
		}
		if overLimit(appendToolCalls(tools, delta["tool_calls"])) {
			return nil, errResponseTooLarge
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read SSE stream: %w", err)
	}
	if chunks == 0 {
		return nil, errors.New("executor: empty SSE stream")
	}

	message := map[string]any{"role": "assistant"}
	if content.Len() > 0 {
		message["content"] = content.String()
	}
	if reasoning.Len() > 0 {
		message["reasoning_content"] = reasoning.String()
	}
	if len(tools) > 0 {
		indexes := make([]int, 0, len(tools))
		for index := range tools {
			indexes = append(indexes, index)
		}
		sort.Ints(indexes)
		calls := make([]any, 0, len(indexes))
		for _, index := range indexes {
			call := tools[index]
			calls = append(calls, map[string]any{
				"id":   call.id,
				"type": "function",
				"function": map[string]any{
					"name":      call.name,
					"arguments": call.arguments.String(),
				},
			})
		}
		message["tool_calls"] = calls
	}
	if finish == "" {
		if len(tools) > 0 {
			finish = "tool_calls"
		} else {
			finish = "stop"
		}
	}
	if created == nil {
		created = 0
	}

	completion := map[string]any{
		"id":      id,
		"object":  "chat.completion",
		"created": created,
		"model":   model,
		"choices": []any{map[string]any{
			"index":         0,
			"message":       message,
			"finish_reason": finish,
		}},
	}
	if usage != nil {
		completion["usage"] = usage
	}
	return completion, nil
}

func appendToolCalls(tools map[int]*streamToolCall, raw any) int {
	fragments, ok := raw.([]any)
	if !ok {
		return 0
	}
	added := 0
	for _, item := range fragments {
		fragment, ok := item.(map[string]any)
		if !ok {
			continue
		}
		index := numberToInt(fragment["index"])
		call := tools[index]
		if call == nil {
			if len(tools) >= maxMergedTools {
				return maxMergedBytes + 1
			}
			call = &streamToolCall{index: index}
			tools[index] = call
		}
		if value, ok := fragment["id"].(string); ok && value != "" && call.id == "" {
			call.id = value
			added += len(value)
		}
		function, _ := fragment["function"].(map[string]any)
		if function == nil {
			continue
		}
		if value, ok := function["name"].(string); ok && value != "" && call.name == "" {
			call.name = value
			added += len(value)
		}
		if value, ok := function["arguments"].(string); ok {
			added += len(value)
			call.arguments.WriteString(value)
		}
	}
	return added
}

func numberToInt(value any) int {
	if number, ok := value.(float64); ok {
		return int(number)
	}
	return 0
}
