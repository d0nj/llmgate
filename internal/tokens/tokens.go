package tokens

import (
	"encoding/json"
	"math"

	"llmgate/internal/types"
)

type Usage struct {
	Prompt     int
	Completion int
	Cached     int
	CacheWrite int
	Reasoning  int
	Total      int
	Estimated  bool
}

func FromPayload(format types.Format, payload map[string]any) Usage {
	if payload == nil {
		return Usage{}
	}
	var raw map[string]any
	switch format {
	case types.FormatOpenAI:
		raw = mapValue(payload["usage"])
	case types.FormatClaude:
		raw = mapValue(payload["usage"])
		if raw == nil {
			raw = mapValue(mapValue(payload["message"])["usage"])
		}
	case types.FormatGemini:
		raw = mapValue(payload["usageMetadata"])
		if raw == nil {
			raw = mapValue(mapValue(payload["response"])["usageMetadata"])
		}
	case types.FormatOpenAIResponses:
		payload = unwrapData(payload)
		raw = mapValue(payload["usage"])
		if raw == nil {
			raw = mapValue(mapValue(payload["response"])["usage"])
		}
	}
	parsed := FromUsage(format, raw)
	if parsed.Prompt <= 0 && parsed.Completion <= 0 {
		return Usage{}
	}
	return parsed
}

func FromUsage(format types.Format, raw map[string]any) Usage {
	if raw == nil {
		return Usage{}
	}
	switch format {
	case types.FormatOpenAI:
		return openAIUsage(raw)
	case types.FormatClaude:
		return claudeUsage(raw)
	case types.FormatGemini:
		return geminiUsage(raw)
	case types.FormatOpenAIResponses:
		return responsesUsage(raw)
	}
	return Usage{}
}

func EstimatePrompt(body map[string]any) int {
	encoded, err := json.Marshal(body)
	if err != nil {
		return 1
	}
	tokens := len(encoded) / 4
	if tokens < 1 {
		return 1
	}
	return tokens
}

func ToOpenAI(usage Usage) map[string]any {
	prompt := clamp(usage.Prompt)
	completion := clamp(usage.Completion)
	cached := clamp(usage.Cached)
	cacheWrite := clamp(usage.CacheWrite)
	reasoning := clamp(usage.Reasoning)
	total := usage.Total
	if total <= 0 {
		total = prompt + completion
	}
	result := map[string]any{
		"prompt_tokens":     prompt,
		"completion_tokens": completion,
		"total_tokens":      total,
	}
	if cached > 0 || cacheWrite > 0 {
		details := map[string]any{}
		if cached > 0 {
			details["cached_tokens"] = cached
		}
		if cacheWrite > 0 {
			details["cache_creation_tokens"] = cacheWrite
		}
		result["prompt_tokens_details"] = details
	}
	if reasoning > 0 {
		result["completion_tokens_details"] = map[string]any{"reasoning_tokens": reasoning}
	}
	return result
}

type Accumulator struct {
	format     types.Format
	prompt     int
	completion int
	cached     int
	cacheWrite int
	reasoning  int
	total      int
	bytes      int
}

func NewAccumulator(format types.Format) *Accumulator {
	return &Accumulator{format: format}
}

func (a *Accumulator) Observe(chunk map[string]any) {
	if a == nil || chunk == nil {
		return
	}
	switch a.format {
	case types.FormatOpenAI:
		a.observeOpenAI(chunk)
	case types.FormatClaude:
		a.observeClaude(chunk)
	case types.FormatGemini:
		a.observeGemini(chunk)
	case types.FormatOpenAIResponses:
		a.observeResponses(chunk)
	}
}

func (a *Accumulator) Result(promptEstimate int) Usage {
	if a == nil {
		return Usage{}
	}
	prompt := a.prompt
	completion := a.completion
	estimated := false
	if prompt == 0 {
		if promptEstimate > 0 {
			prompt = promptEstimate
		}
		estimated = true
	}
	if completion == 0 && a.bytes > 0 {
		completion = a.bytes / 4
		if completion < 1 {
			completion = 1
		}
		estimated = true
	}
	total := a.total
	if total == 0 {
		total = prompt + completion
	}
	return Usage{
		Prompt:     clamp(prompt),
		Completion: clamp(completion),
		Cached:     clamp(a.cached),
		CacheWrite: clamp(a.cacheWrite),
		Reasoning:  clamp(a.reasoning),
		Total:      clamp(total),
		Estimated:  estimated,
	}
}

func openAIUsage(raw map[string]any) Usage {
	prompt := tokenValue(raw["prompt_tokens"])
	if prompt == 0 {
		prompt = tokenValue(raw["input_tokens"])
	}
	completion := tokenValue(raw["completion_tokens"])
	if completion == 0 {
		completion = tokenValue(raw["output_tokens"])
	}
	cached := detailValue(raw, "prompt_tokens_details", "cached_tokens")
	if cached == 0 {
		cached = detailValue(raw, "input_tokens_details", "cached_tokens")
	}
	cacheWrite := detailValue(raw, "prompt_tokens_details", "cache_creation_tokens")
	if cacheWrite == 0 {
		cacheWrite = detailValue(raw, "input_tokens_details", "cache_creation_tokens")
	}
	reasoning := detailValue(raw, "completion_tokens_details", "reasoning_tokens")
	if reasoning == 0 {
		reasoning = detailValue(raw, "output_tokens_details", "reasoning_tokens")
	}
	return Usage{
		Prompt:     prompt,
		Completion: completion,
		Cached:     cached,
		CacheWrite: cacheWrite,
		Reasoning:  reasoning,
		Total:      tokenValue(raw["total_tokens"]),
	}
}

func claudeUsage(raw map[string]any) Usage {
	input := tokenValue(raw["input_tokens"])
	cached := tokenValue(raw["cache_read_input_tokens"])
	cacheWrite := tokenValue(raw["cache_creation_input_tokens"])
	return Usage{
		Prompt:     input + cached + cacheWrite,
		Completion: tokenValue(raw["output_tokens"]),
		Cached:     cached,
		CacheWrite: cacheWrite,
		Total:      tokenValue(raw["total_tokens"]),
	}
}

func geminiUsage(raw map[string]any) Usage {
	prompt := tokenValue(raw["promptTokenCount"])
	thoughts := tokenValue(raw["thoughtsTokenCount"])
	return Usage{
		Prompt:     prompt,
		Completion: tokenValue(raw["candidatesTokenCount"]) + thoughts,
		Cached:     tokenValue(raw["cachedContentTokenCount"]),
		Reasoning:  thoughts,
		Total:      tokenValue(raw["totalTokenCount"]),
	}
}

func responsesUsage(raw map[string]any) Usage {
	prompt := tokenValue(raw["input_tokens"])
	if prompt == 0 {
		prompt = tokenValue(raw["prompt_tokens"])
	}
	completion := tokenValue(raw["output_tokens"])
	if completion == 0 {
		completion = tokenValue(raw["completion_tokens"])
	}
	cached := detailValue(raw, "input_tokens_details", "cached_tokens")
	if cached == 0 {
		cached = detailValue(raw, "prompt_tokens_details", "cached_tokens")
	}
	reasoning := detailValue(raw, "output_tokens_details", "reasoning_tokens")
	if reasoning == 0 {
		reasoning = detailValue(raw, "completion_tokens_details", "reasoning_tokens")
	}
	return Usage{
		Prompt:     prompt,
		Completion: completion,
		Cached:     cached,
		Reasoning:  reasoning,
		Total:      tokenValue(raw["total_tokens"]),
	}
}

func (a *Accumulator) observeOpenAI(chunk map[string]any) {
	a.observeUsage(FromUsage(types.FormatOpenAI, mapValue(chunk["usage"])))
	for _, raw := range sliceValue(chunk["choices"]) {
		choice := mapValue(raw)
		delta := mapValue(choice["delta"])
		if delta == nil {
			delta = mapValue(choice["message"])
		}
		a.observeText(stringValue(delta["content"]))
		a.observeText(firstString(delta, "reasoning_content", "reasoning"))
		for _, rawCall := range sliceValue(delta["tool_calls"]) {
			function := mapValue(mapValue(rawCall)["function"])
			a.observeText(stringValue(function["arguments"]))
		}
	}
}

func (a *Accumulator) observeClaude(chunk map[string]any) {
	a.observeUsage(FromPayload(types.FormatClaude, chunk))
	if stringValue(chunk["type"]) != "content_block_delta" {
		return
	}
	delta := mapValue(chunk["delta"])
	switch stringValue(delta["type"]) {
	case "text_delta":
		a.observeText(stringValue(delta["text"]))
	case "thinking_delta":
		a.observeText(stringValue(delta["thinking"]))
	case "input_json_delta":
		a.observeText(stringValue(delta["partial_json"]))
	}
}

func (a *Accumulator) observeGemini(chunk map[string]any) {
	response := mapValue(chunk["response"])
	if response == nil {
		response = chunk
	}
	a.observeUsage(FromPayload(types.FormatGemini, chunk))
	for _, rawCandidate := range sliceValue(response["candidates"]) {
		content := mapValue(mapValue(rawCandidate)["content"])
		for _, rawPart := range sliceValue(content["parts"]) {
			a.observeText(stringValue(mapValue(rawPart)["text"]))
		}
	}
}

func (a *Accumulator) observeResponses(chunk map[string]any) {
	a.observeUsage(FromPayload(types.FormatOpenAIResponses, chunk))
	event := stringValue(chunk["type"])
	if event == "" {
		event = stringValue(chunk["event"])
	}
	data := unwrapData(chunk)
	if event == "" {
		event = stringValue(data["type"])
		if event == "" {
			event = stringValue(data["event"])
		}
	}
	switch event {
	case "response.output_text.delta", "response.reasoning_summary_text.delta", "response.function_call_arguments.delta":
		a.observeText(stringValue(data["delta"]))
	}
}

func (a *Accumulator) observeUsage(usage Usage) {
	if usage.Prompt > a.prompt {
		a.prompt = usage.Prompt
	}
	if usage.Completion > a.completion {
		a.completion = usage.Completion
	}
	if usage.Cached > a.cached {
		a.cached = usage.Cached
	}
	if usage.CacheWrite > a.cacheWrite {
		a.cacheWrite = usage.CacheWrite
	}
	if usage.Reasoning > a.reasoning {
		a.reasoning = usage.Reasoning
	}
	if usage.Total > a.total {
		a.total = usage.Total
	}
}

func (a *Accumulator) observeText(text string) {
	if text != "" {
		a.bytes += len(text)
	}
}

func detailValue(usage map[string]any, detailsKey, key string) int {
	return tokenValue(mapValue(usage[detailsKey])[key])
}

func unwrapData(payload map[string]any) map[string]any {
	if data := mapValue(payload["data"]); data != nil {
		return data
	}
	return payload
}

func clamp(value int) int {
	if value < 0 {
		return 0
	}
	return value
}

func mapValue(value any) map[string]any {
	valueMap, _ := value.(map[string]any)
	return valueMap
}

func sliceValue(value any) []any {
	valueSlice, _ := value.([]any)
	return valueSlice
}

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func firstString(values map[string]any, keys ...string) string {
	for _, key := range keys {
		if text := stringValue(values[key]); text != "" {
			return text
		}
	}
	return ""
}

func tokenValue(value any) int {
	number, ok := numberValue(value)
	if !ok || math.IsNaN(number) || math.IsInf(number, 0) {
		return 0
	}
	if number <= 0 {
		return 0
	}
	const maxInt = int(^uint(0) >> 1)
	if number >= float64(maxInt) {
		return maxInt
	}
	return int(number)
}

func numberValue(value any) (float64, bool) {
	switch number := value.(type) {
	case float64:
		return number, true
	case float32:
		return float64(number), true
	case int:
		return float64(number), true
	case int8:
		return float64(number), true
	case int16:
		return float64(number), true
	case int32:
		return float64(number), true
	case int64:
		return float64(number), true
	case uint:
		return float64(number), true
	case uint8:
		return float64(number), true
	case uint16:
		return float64(number), true
	case uint32:
		return float64(number), true
	case uint64:
		return float64(number), true
	case json.Number:
		parsed, err := number.Float64()
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}
