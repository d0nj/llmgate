package gateway

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"llmgate/internal/provider"
	"llmgate/internal/tokens"
	"llmgate/internal/types"
)

var (
	errStreamIdle       = errors.New("upstream stream idle timeout")
	errSSELineTooLong   = errors.New("upstream SSE line is too long")
	errResponseTooLarge = errors.New("upstream response is too large")
)

var (
	maxSSELineBytes = 8 << 20
	maxStreamBytes  = 64 << 20
)

const maxPartialBytes = 256 << 10

type sseEvent struct {
	name string
	data string
}

func readSSELine(reader *bufio.Reader) (string, error) {
	var line []byte
	for {
		fragment, err := reader.ReadSlice('\n')
		if len(line)+len(fragment) > maxSSELineBytes {
			return "", errSSELineTooLong
		}
		line = append(line, fragment...)
		if err == bufio.ErrBufferFull {
			continue
		}
		if err != nil && len(line) == 0 {
			return "", err
		}
		return string(line), err
	}
}

func readSSEEvent(reader *bufio.Reader, budget int) (sseEvent, error) {
	if budget <= 0 {
		return sseEvent{}, errResponseTooLarge
	}
	var event sseEvent
	var data []string
	used := 0
	for {
		line, err := readSSELine(reader)
		used += len(line)
		if used > budget {
			return sseEvent{}, errResponseTooLarge
		}
		if err != nil && len(line) == 0 {
			if len(data) > 0 {
				event.data = strings.Join(data, "\n")
				return event, nil
			}
			return sseEvent{}, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			if len(data) > 0 || event.name != "" {
				event.data = strings.Join(data, "\n")
				return event, nil
			}
			if err != nil {
				return sseEvent{}, err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			if err != nil {
				return sseEvent{}, err
			}
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if found {
			value = strings.TrimPrefix(value, " ")
			switch field {
			case "event":
				event.name = value
			case "data":
				data = append(data, value)
			}
		}
		if err != nil {
			event.data = strings.Join(data, "\n")
			return event, nil
		}
	}
}

type streamSession struct {
	mu              sync.Mutex
	started         bool
	contentSent     bool
	lastWrite       time.Time
	partial         strings.Builder
	disqualified    bool
	originalID      string
	originalModel   string
	originalCreated any
	textBlock       int
	textBlockSeen   bool
	blockClosed     bool
	terminalSent    bool
}

func writeStreamHeaders(w http.ResponseWriter, route *provider.Route, upstreamHeader http.Header, fallback bool) {
	copyUpstreamHeaders(w, upstreamHeader)
	w.Header().Set("x-llmgate-provider", route.Provider.ID)
	w.Header().Set("x-llmgate-model", route.UpstreamID)
	if fallback {
		w.Header().Set("x-llmgate-fallback", "true")
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache, no-transform")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}

func (s *streamSession) setHeader(w http.ResponseWriter, key, value string) {
	if s == nil {
		w.Header().Set(key, value)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.started {
		return
	}
	w.Header().Set(key, value)
}

func (s *streamSession) appendPartial(text string) {
	if text == "" || s.disqualified {
		return
	}
	if s.partial.Len()+len(text) > maxPartialBytes {
		s.disqualified = true
		return
	}
	s.partial.WriteString(text)
}

func startStreamHeartbeat(w http.ResponseWriter, flusher http.Flusher, session *streamSession, interval time.Duration, start func()) func() {
	if interval <= 0 {
		return func() {}
	}
	done := make(chan struct{})
	var heartbeat sync.WaitGroup
	heartbeat.Add(1)
	go func() {
		defer heartbeat.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				session.mu.Lock()
				if time.Since(session.lastWrite) < interval {
					session.mu.Unlock()
					continue
				}
				start()
				_, err := io.WriteString(w, ": keep-alive\n\n")
				if err == nil {
					flusher.Flush()
					session.lastWrite = time.Now()
				}
				session.mu.Unlock()
				if err != nil {
					return
				}
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			close(done)
			heartbeat.Wait()
		})
	}
}

func recordStreamChunk(source types.Format, chunk map[string]any, session *streamSession) {
	if session == nil || chunk == nil {
		return
	}
	switch source {
	case types.FormatOpenAI:
		if id, ok := chunk["id"].(string); ok && session.originalID == "" {
			session.originalID = id
		}
		if model, ok := chunk["model"].(string); ok && session.originalModel == "" {
			session.originalModel = model
		}
		if created, ok := chunk["created"]; ok && session.originalCreated == nil {
			session.originalCreated = created
		}
		choices, _ := chunk["choices"].([]any)
		for _, raw := range choices {
			choice, _ := raw.(map[string]any)
			if choice == nil {
				continue
			}
			delta, _ := choice["delta"].(map[string]any)
			if delta == nil {
				continue
			}
			for _, key := range []string{"tool_calls", "function_call", "reasoning_content", "reasoning", "refusal"} {
				if value, exists := delta[key]; exists && meaningfulChunkValue(value) {
					session.disqualified = true
				}
			}
			content, exists := delta["content"]
			if !exists || content == nil {
				continue
			}
			text, ok := content.(string)
			if !ok {
				session.disqualified = true
				continue
			}
			session.appendPartial(text)
		}
	case types.FormatClaude:
		kind, _ := chunk["type"].(string)
		switch kind {
		case "content_block_start":
			block, _ := chunk["content_block"].(map[string]any)
			blockType, _ := block["type"].(string)
			if blockType != "text" {
				session.disqualified = true
				break
			}
			if session.textBlockSeen && session.textBlock != intField(chunk["index"]) {
				session.disqualified = true
				break
			}
			session.textBlockSeen = true
			session.textBlock = intField(chunk["index"])
			text, _ := block["text"].(string)
			session.appendPartial(text)
		case "content_block_delta":
			delta, _ := chunk["delta"].(map[string]any)
			deltaType, _ := delta["type"].(string)
			switch deltaType {
			case "text_delta":
				text, _ := delta["text"].(string)
				session.appendPartial(text)
			case "thinking_delta", "input_json_delta", "citations_delta":
				session.disqualified = true
			}
		}
	case types.FormatOpenAIResponses:
		session.disqualified = true
	}
}

func markSentChunk(source types.Format, chunk map[string]any, session *streamSession) {
	if session == nil || chunk == nil {
		return
	}
	if source != types.FormatClaude {
		return
	}
	switch kind, _ := chunk["type"].(string); kind {
	case "content_block_stop":
		session.blockClosed = true
	case "message_stop":
		session.terminalSent = true
	}
}

func intField(value any) int {
	switch typed := value.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	}
	return 0
}

func meaningfulChunkValue(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return typed != ""
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	}
	return true
}

func (g *Gateway) relayStream(w http.ResponseWriter, r *http.Request, upstream io.ReadCloser, route *provider.Route, upstreamHeader http.Header, source types.Format, promptEstimate int, fallback bool, idleTimeout time.Duration, session *streamSession) (used tokens.Usage, committed bool, err error) {
	defer upstream.Close()

	accumulator := tokens.NewAccumulator(route.Target)
	defer func() { used = accumulator.Result(promptEstimate) }()

	flusher, ok := w.(http.Flusher)
	if !ok {
		return tokens.Usage{}, false, errors.New("streaming unsupported by host")
	}
	if session == nil {
		session = &streamSession{}
	}

	session.mu.Lock()
	session.lastWrite = time.Now()
	session.mu.Unlock()

	startLocked := func() {
		if session.started {
			return
		}
		writeStreamHeaders(w, route, upstreamHeader, fallback)
		session.started = true
	}

	writeLocked := func(fn func() error) error {
		session.mu.Lock()
		defer session.mu.Unlock()
		if err := fn(); err != nil {
			return err
		}
		session.lastWrite = time.Now()
		return nil
	}

	var idleFired atomic.Bool
	var idle *time.Timer
	if idleTimeout > 0 {
		idle = time.AfterFunc(idleTimeout, func() {
			idleFired.Store(true)
			upstream.Close()
		})
		defer idle.Stop()
	}

	var buffered []map[string]any
	bufferBytes := 0
	streamBytes := 0
	hasContent := false
	sawFinish := false
	var postFinish *time.Timer
	markFinish := func() {
		if sawFinish {
			return
		}
		sawFinish = true
		postFinish = time.AfterFunc(5*time.Second, func() {
			upstream.Close()
		})
	}
	defer func() {
		if postFinish != nil {
			postFinish.Stop()
		}
	}()

	commit := func() error {
		session.mu.Lock()
		defer session.mu.Unlock()
		if session.contentSent {
			return nil
		}
		startLocked()
		session.contentSent = true
		committed = true
		for _, output := range buffered {
			if err := writeStreamChunk(w, source, output); err != nil {
				return err
			}
			markSentChunk(source, output, session)
		}
		buffered = nil
		session.lastWrite = time.Now()
		flusher.Flush()
		return nil
	}

	state := g.translator.NewState(source)
	reader := bufio.NewReaderSize(upstream, 64*1024)

	for {
		select {
		case <-r.Context().Done():
			return tokens.Usage{}, committed, r.Context().Err()
		default:
		}

		event, readErr := readSSEEvent(reader, maxStreamBytes-streamBytes)
		if idle != nil && !idleFired.Load() {
			idle.Reset(idleTimeout)
		}
		if readErr != nil {
			if sawFinish {
				break
			}
			if idleFired.Load() {
				return tokens.Usage{}, committed, errStreamIdle
			}
			if r.Context().Err() != nil {
				return tokens.Usage{}, committed, r.Context().Err()
			}
			if errors.Is(readErr, io.EOF) {
				if committed {
					return tokens.Usage{}, true, errors.New("upstream stream ended before a finish event")
				}
				return tokens.Usage{}, false, io.ErrUnexpectedEOF
			}
			return tokens.Usage{}, committed, readErr
		}
		streamBytes += len(event.name) + len(event.data) + 8
		if streamBytes > maxStreamBytes {
			return tokens.Usage{}, committed, errResponseTooLarge
		}
		if event.data == "" {
			continue
		}
		if event.data == "[DONE]" {
			markFinish()
			break
		}

		var chunk map[string]any
		if err := json.Unmarshal([]byte(event.data), &chunk); err != nil {
			continue
		}
		if message, isError := upstreamStreamError(event, chunk); isError {
			if sawFinish {
				break
			}
			return tokens.Usage{}, committed, errors.New(message)
		}
		accumulator.Observe(chunk)
		outputs, err := g.translator.TranslateResponse(route.Target, source, chunk, state)
		if err != nil {
			return tokens.Usage{}, committed, err
		}
		for _, output := range outputs {
			recordStreamChunk(source, output, session)
			if streamChunkHasFinish(source, output) {
				markFinish()
			}
		}
		if committed {
			if err := writeLocked(func() error {
				for _, output := range outputs {
					if err := writeStreamChunk(w, source, output); err != nil {
						return err
					}
					markSentChunk(source, output, session)
				}
				return nil
			}); err != nil {
				return tokens.Usage{}, true, err
			}
			session.mu.Lock()
			flusher.Flush()
			session.lastWrite = time.Now()
			session.mu.Unlock()
			continue
		}
		if !hasContent {
			for _, output := range outputs {
				if streamChunkHasContent(source, output) {
					hasContent = true
					break
				}
			}
		}
		buffered = append(buffered, outputs...)
		bufferBytes += len(event.data)
		if hasContent || len(buffered) >= 64 || bufferBytes >= 256<<10 {
			if err := commit(); err != nil {
				return tokens.Usage{}, true, err
			}
		}
	}

	tail, tailErr := g.translator.Flush(route.Target, source, state)
	if tailErr != nil {
		return tokens.Usage{}, committed, tailErr
	}
	if len(tail) > 0 {
		if !hasContent {
			for _, output := range tail {
				if streamChunkHasContent(source, output) {
					hasContent = true
					break
				}
			}
		}
		for _, output := range tail {
			recordStreamChunk(source, output, session)
			if streamChunkHasFinish(source, output) {
				markFinish()
			}
		}
		if committed {
			if err := writeLocked(func() error {
				for _, output := range tail {
					if err := writeStreamChunk(w, source, output); err != nil {
						return err
					}
					markSentChunk(source, output, session)
				}
				return nil
			}); err != nil {
				return tokens.Usage{}, true, err
			}
		} else {
			buffered = append(buffered, tail...)
		}
	}
	if !committed {
		if err := commit(); err != nil {
			return tokens.Usage{}, true, err
		}
	}
	if source == types.FormatClaude && sawFinish && !session.terminalSent {
		if err := writeLocked(func() error {
			if session.textBlockSeen && !session.blockClosed {
				if err := writeStreamChunk(w, source, map[string]any{"type": "content_block_stop", "index": session.textBlock}); err != nil {
					return err
				}
				session.blockClosed = true
			}
			return writeStreamChunk(w, source, map[string]any{"type": "message_stop"})
		}); err != nil {
			return tokens.Usage{}, true, err
		}
		session.terminalSent = true
	}
	if source == types.FormatOpenAI {
		if err := writeLocked(func() error {
			_, err := io.WriteString(w, "data: [DONE]\n\n")
			return err
		}); err != nil {
			return tokens.Usage{}, true, err
		}
	}
	session.mu.Lock()
	flusher.Flush()
	session.lastWrite = time.Now()
	session.mu.Unlock()
	return tokens.Usage{}, true, nil
}

func streamChunkHasFinish(source types.Format, chunk map[string]any) bool {
	switch source {
	case types.FormatClaude:
		kind, _ := chunk["type"].(string)
		if kind == "message_stop" {
			return true
		}
		if kind == "message_delta" {
			delta, _ := chunk["delta"].(map[string]any)
			reason, _ := delta["stop_reason"].(string)
			return reason != ""
		}
		return false
	case types.FormatOpenAIResponses:
		kind, _ := chunk["type"].(string)
		return kind == "response.completed" || kind == "response.incomplete"
	default:
		choices, _ := chunk["choices"].([]any)
		for _, raw := range choices {
			choice, _ := raw.(map[string]any)
			if reason, _ := choice["finish_reason"].(string); reason != "" {
				return true
			}
		}
	}
	return false
}

func upstreamStreamError(event sseEvent, chunk map[string]any) (string, bool) {
	if strings.EqualFold(event.name, "error") {
		return upstreamErrorMessage([]byte(event.data), http.StatusBadGateway), true
	}
	if value, ok := chunk["error"]; ok && value != nil {
		return upstreamErrorMessage([]byte(event.data), http.StatusBadGateway), true
	}
	if kind, _ := chunk["type"].(string); kind == "error" {
		return upstreamErrorMessage([]byte(event.data), http.StatusBadGateway), true
	}
	return "", false
}

func streamChunkHasContent(source types.Format, chunk map[string]any) bool {
	switch source {
	case types.FormatClaude:
		kind, _ := chunk["type"].(string)
		switch kind {
		case "content_block_start":
			block, _ := chunk["content_block"].(map[string]any)
			if block == nil {
				return false
			}
			if text, _ := block["text"].(string); text != "" {
				return true
			}
			blockType, _ := block["type"].(string)
			return blockType == "tool_use" || blockType == "server_tool_use"
		case "content_block_delta":
			delta, _ := chunk["delta"].(map[string]any)
			if delta == nil {
				return false
			}
			for _, key := range []string{"text", "thinking", "partial_json"} {
				if text, _ := delta[key].(string); text != "" {
					return true
				}
			}
		}
	case types.FormatOpenAIResponses:
		kind, _ := chunk["type"].(string)
		switch kind {
		case "response.output_text.delta", "response.function_call_arguments.delta",
			"response.reasoning_text.delta", "response.reasoning_summary_text.delta",
			"response.refusal.delta":
			if text, _ := chunk["delta"].(string); text != "" {
				return true
			}
		case "response.content_part.added":
			part, _ := chunk["part"].(map[string]any)
			if part != nil {
				if text, _ := part["text"].(string); text != "" {
					return true
				}
			}
		case "response.output_item.added":
			item, _ := chunk["item"].(map[string]any)
			if item != nil {
				if kind, _ := item["type"].(string); kind == "function_call" {
					return true
				}
			}
		}
	default:
		choices, _ := chunk["choices"].([]any)
		for _, raw := range choices {
			choice, _ := raw.(map[string]any)
			if choice == nil {
				continue
			}
			for _, key := range []string{"delta", "message"} {
				delta, _ := choice[key].(map[string]any)
				if delta == nil {
					continue
				}
				if text, _ := delta["content"].(string); text != "" {
					return true
				}
				if calls, _ := delta["tool_calls"].([]any); len(calls) > 0 {
					return true
				}
				if call, _ := delta["function_call"].(map[string]any); call != nil {
					return true
				}
				for _, field := range []string{"reasoning_content", "reasoning", "refusal"} {
					if text, _ := delta[field].(string); text != "" {
						return true
					}
				}
			}
		}
	}
	return false
}

func writeStreamChunk(w io.Writer, source types.Format, chunk map[string]any) error {
	switch source {
	case types.FormatClaude:
		eventType, _ := chunk["type"].(string)
		if eventType == "" {
			eventType = "message"
		}
		data, err := json.Marshal(chunk)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, data)
		return err
	case types.FormatOpenAIResponses:
		eventType, payload := responsesEvent(chunk)
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		if eventType == "" {
			_, err = fmt.Fprintf(w, "data: %s\n\n", data)
			return err
		}
		_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", eventType, data)
		return err
	default:
		data, err := json.Marshal(chunk)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(w, "data: %s\n\n", data)
		return err
	}
}

func responsesEvent(chunk map[string]any) (string, map[string]any) {
	eventType, _ := chunk["event"].(string)
	payload, hasPayload := chunk["data"].(map[string]any)
	if eventType != "" && hasPayload {
		return eventType, payload
	}
	if eventType != "" && !hasPayload {
		copied := make(map[string]any, len(chunk))
		for key, value := range chunk {
			if key != "event" {
				copied[key] = value
			}
		}
		return eventType, copied
	}
	if typed, ok := chunk["type"].(string); ok {
		return typed, chunk
	}
	return "", chunk
}

func writeStreamError(w io.Writer, source types.Format, status int, message string) {
	switch source {
	case types.FormatClaude:
		body, _ := json.Marshal(claudeError(status, message))
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", body)
	case types.FormatOpenAIResponses:
		body, _ := json.Marshal(openAIError(status, message))
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", body)
	default:
		body, _ := json.Marshal(openAIError(status, message))
		fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", body)
	}
}

func isClientGone(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.Canceled)
}

func isDeadlineExceeded(ctx context.Context) bool {
	return errors.Is(ctx.Err(), context.DeadlineExceeded)
}
