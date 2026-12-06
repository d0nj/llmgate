package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

func streamIncludesUsage(body map[string]any) bool {
	options, _ := body["stream_options"].(map[string]any)
	value, _ := options["include_usage"].(bool)
	return value
}

func (g *Gateway) relayJSONStream(w http.ResponseWriter, session *streamSession, route *provider.Route, source types.Format, payload map[string]any, fallback bool, promptEstimate int, includeUsage bool) (tokens.Usage, error) {
	translated, err := g.translator.TranslateJSON(route.Target, source, payload)
	if err != nil {
		return tokens.Usage{}, err
	}

	used := tokens.FromPayload(route.Target, payload)
	if used.Prompt == 0 {
		used.Prompt = promptEstimate
		used.Estimated = true
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		return tokens.Usage{}, errors.New("streaming unsupported by host")
	}

	session.mu.Lock()
	if !session.started {
		writeStreamHeaders(w, route, nil, fallback)
		session.started = true
	}
	session.mu.Unlock()

	writeChunk := func(chunk map[string]any) error {
		session.mu.Lock()
		defer session.mu.Unlock()
		if err := writeStreamChunk(w, source, chunk); err != nil {
			return err
		}
		session.lastWrite = time.Now()
		return nil
	}
	writeRaw := func(value string) error {
		session.mu.Lock()
		defer session.mu.Unlock()
		_, err := io.WriteString(w, value)
		session.lastWrite = time.Now()
		return err
	}
	flush := func() {
		session.mu.Lock()
		flusher.Flush()
		session.mu.Unlock()
	}

	switch source {
	case types.FormatOpenAI:
		choices, _ := translated["choices"].([]any)
		if len(choices) == 0 {
			return used, errors.New("upstream response has no choices")
		}
		choice, _ := choices[0].(map[string]any)
		message, _ := choice["message"].(map[string]any)
		delta := map[string]any{"role": "assistant"}
		for _, key := range []string{"content", "tool_calls", "function_call", "refusal", "reasoning_content", "reasoning"} {
			if value, exists := message[key]; exists && value != nil {
				delta[key] = value
			}
		}
		finish, _ := choice["finish_reason"].(string)
		if finish == "" {
			finish = "stop"
		}
		chunk := map[string]any{
			"id":      translated["id"],
			"object":  "chat.completion.chunk",
			"created": translated["created"],
			"model":   translated["model"],
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}},
		}
		if chunk["id"] == nil {
			chunk["id"] = "chatcmpl-stream"
		}
		if chunk["created"] == nil {
			chunk["created"] = 0
		}
		if chunk["model"] == nil {
			chunk["model"] = route.UpstreamID
		}
		if err := writeChunk(chunk); err != nil {
			return used, err
		}
		session.contentSent = true
		if includeUsage {
			if err := writeChunk(map[string]any{
				"id":      chunk["id"],
				"object":  "chat.completion.chunk",
				"created": chunk["created"],
				"model":   chunk["model"],
				"choices": []any{},
				"usage":   tokens.ToOpenAI(used),
			}); err != nil {
				return used, err
			}
		}
		if err := writeRaw("data: [DONE]\n\n"); err != nil {
			return used, err
		}
	case types.FormatClaude:
		content, _ := translated["content"].([]any)
		message := map[string]any{
			"id":      translated["id"],
			"type":    "message",
			"role":    "assistant",
			"content": []any{},
			"model":   translated["model"],
			"usage":   map[string]any{"input_tokens": used.Prompt, "output_tokens": 0},
		}
		if message["id"] == nil {
			message["id"] = "msg_stream"
		}
		if message["model"] == nil {
			message["model"] = route.UpstreamID
		}
		if err := writeChunk(map[string]any{"type": "message_start", "message": message}); err != nil {
			return used, err
		}
		for index, raw := range content {
			block, _ := raw.(map[string]any)
			if block == nil {
				continue
			}
			blockType, _ := block["type"].(string)
			start := map[string]any{"type": blockType}
			for _, key := range []string{"id", "name", "data"} {
				if value, exists := block[key]; exists {
					start[key] = value
				}
			}
			switch blockType {
			case "text":
				start["text"] = ""
			case "thinking":
				start["thinking"] = ""
			case "tool_use":
				start["input"] = map[string]any{}
			}
			if err := writeChunk(map[string]any{"type": "content_block_start", "index": index, "content_block": start}); err != nil {
				return used, err
			}
			switch blockType {
			case "text":
				if text, _ := block["text"].(string); text != "" {
					if err := writeChunk(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "text_delta", "text": text}}); err != nil {
						return used, err
					}
					session.contentSent = true
				}
			case "thinking":
				if text, _ := block["thinking"].(string); text != "" {
					if err := writeChunk(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "thinking_delta", "thinking": text}}); err != nil {
						return used, err
					}
				}
			case "tool_use":
				input, _ := json.Marshal(block["input"])
				if err := writeChunk(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(input)}}); err != nil {
					return used, err
				}
				session.contentSent = true
			}
			if err := writeChunk(map[string]any{"type": "content_block_stop", "index": index}); err != nil {
				return used, err
			}
		}
		stop, _ := translated["stop_reason"].(string)
		if stop == "" {
			stop = "end_turn"
		}
		if err := writeChunk(map[string]any{
			"type":  "message_delta",
			"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil},
			"usage": map[string]any{"output_tokens": used.Completion},
		}); err != nil {
			return used, err
		}
		if err := writeChunk(map[string]any{"type": "message_stop"}); err != nil {
			return used, err
		}
	case types.FormatOpenAIResponses:
		return used, errors.New("upstream returned a non-streaming Responses payload")
	default:
		return used, errors.New("upstream returned a non-streaming payload")
	}

	flush()
	session.terminalSent = true
	return used, nil
}
