package translate

func adjustMaxTokens(body map[string]any, ceiling int) int {
	maxTokens := 0
	if value, ok := asFloat(body["max_completion_tokens"]); ok && value > 0 {
		maxTokens = int(value)
	} else if value, ok := asFloat(body["max_tokens"]); ok && value > 0 {
		maxTokens = int(value)
	}
	if maxTokens == 0 {
		maxTokens = DefaultMaxTokens
	}
	if tools := getSlice(body, "tools"); len(tools) > 0 && maxTokens < DefaultMinTokens {
		maxTokens = DefaultMinTokens
	}
	if thinking := getMap(body, "thinking"); thinking != nil {
		if budget, ok := asFloat(thinking["budget_tokens"]); ok && budget > 0 && float64(maxTokens) <= budget {
			maxTokens = int(budget) + 1024
		}
	}
	if maxTokens > ceiling {
		maxTokens = ceiling
	}
	if maxTokens <= 0 {
		maxTokens = DefaultMaxTokens
	}
	return maxTokens
}
