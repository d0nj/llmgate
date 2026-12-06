package translate

import (
	"regexp"
	"strings"
)

var levelToBudget = map[string]int{
	"none":    0,
	"minimal": 512,
	"low":     1024,
	"medium":  8192,
	"high":    24576,
	"xhigh":   32768,
	"max":     128000,
}

var modelSuffixRe = regexp.MustCompile(`^(.*)\(([^()]+)\)\s*$`)
var claudeAdaptiveModelRe = regexp.MustCompile(`claude-(?:opus|sonnet|haiku|fable)[-._]?(?:[5-9]|[4][-._]?[6-9])`)

func parseModelSuffix(model string) (string, map[string]any) {
	match := modelSuffixRe.FindStringSubmatch(model)
	if match == nil {
		return model, nil
	}
	cleanModel := strings.TrimSpace(match[1])
	raw := strings.ToLower(strings.TrimSpace(match[2]))
	switch {
	case raw == "none" || raw == "off":
		return cleanModel, map[string]any{"mode": "none"}
	case raw == "auto":
		return cleanModel, map[string]any{"mode": "auto"}
	case raw == "ultra":
		return cleanModel, map[string]any{"mode": "level", "level": raw}
	}
	if budget, err := parseIntString(raw); err == nil {
		return cleanModel, map[string]any{"mode": "budget", "budget": budget}
	}
	if _, ok := levelToBudget[raw]; ok {
		return cleanModel, map[string]any{"mode": "level", "level": raw}
	}
	return cleanModel, nil
}

func parseIntString(text string) (int, error) {
	if text == "" {
		return 0, errInvalidInt
	}
	value := 0
	for _, ch := range text {
		if ch < '0' || ch > '9' {
			return 0, errInvalidInt
		}
		value = value*10 + int(ch-'0')
	}
	return value, nil
}

type invalidIntError struct{}

func (invalidIntError) Error() string { return "invalid integer" }

var errInvalidInt = invalidIntError{}

func extractThinking(body map[string]any) map[string]any {
	if body == nil {
		return nil
	}
	if outputConfig := getMap(body, "output_config"); outputConfig != nil {
		if effort, ok := outputConfig["effort"].(string); ok && effort != "" {
			level := strings.ToLower(effort)
			if level == "none" || level == "off" {
				return map[string]any{"mode": "none"}
			}
			if level == "auto" {
				return map[string]any{"mode": "auto"}
			}
			return map[string]any{"mode": "level", "level": level}
		}
	}

	effort, _ := body["reasoning_effort"].(string)
	if effort == "" {
		if reasoning, ok := body["reasoning"].(map[string]any); ok {
			effort, _ = reasoning["effort"].(string)
		}
	}
	if effort != "" {
		level := strings.ToLower(effort)
		if level == "none" || level == "off" {
			return map[string]any{"mode": "none"}
		}
		if level == "auto" {
			return map[string]any{"mode": "auto"}
		}
		return map[string]any{"mode": "level", "level": level}
	}

	if thinking, ok := body["thinking"].(map[string]any); ok {
		switch getString(thinking, "type") {
		case "disabled":
			return map[string]any{"mode": "none"}
		case "adaptive", "enabled":
			if budget, ok := asFloat(thinking["budget_tokens"]); ok && budget > 0 {
				return map[string]any{"mode": "budget", "budget": int(budget)}
			}
			return map[string]any{"mode": "auto"}
		}
	}

	var thinkingConfig map[string]any
	if tc := getMap(body, "thinkingConfig"); tc != nil {
		thinkingConfig = tc
	} else if gc := getMap(body, "generationConfig"); gc != nil {
		thinkingConfig = getMap(gc, "thinkingConfig")
	}
	if thinkingConfig == nil {
		if request := getMap(body, "request"); request != nil {
			if gc := getMap(request, "generationConfig"); gc != nil {
				thinkingConfig = getMap(gc, "thinkingConfig")
			}
		}
	}
	if thinkingConfig != nil {
		if level, ok := thinkingConfig["thinkingLevel"].(string); ok {
			return map[string]any{"mode": "level", "level": strings.ToLower(level)}
		}
		if budget, ok := asFloat(thinkingConfig["thinkingBudget"]); ok {
			switch {
			case budget == 0:
				return map[string]any{"mode": "none"}
			case budget < 0:
				return map[string]any{"mode": "auto"}
			default:
				return map[string]any{"mode": "budget", "budget": int(budget)}
			}
		}
	}

	if value, ok := body["enable_thinking"].(bool); ok {
		if !value {
			return map[string]any{"mode": "none"}
		}
		if budget, ok := asFloat(body["thinking_budget"]); ok && budget > 0 {
			return map[string]any{"mode": "budget", "budget": int(budget)}
		}
		return map[string]any{"mode": "auto"}
	}

	return nil
}

func openAIThinkingDisplay(body map[string]any) string {
	if reasoning, ok := body["reasoning"].(map[string]any); ok {
		if summary, ok := reasoning["summary"].(string); ok && summary != "" && summary != "none" {
			return "summarized"
		}
	}
	if _, ok := body["reasoning_effort"].(string); ok {
		return "summarized"
	}
	return ""
}

func captureThinking(body map[string]any) map[string]any {
	cfg := extractThinking(body)
	if cfg == nil || getString(cfg, "mode") == "none" {
		return cfg
	}
	display := openAIThinkingDisplay(body)
	if display == "" {
		return cfg
	}
	captured := cloneMap(cfg)
	captured["display"] = display
	return captured
}

func stripAllThinking(body map[string]any) {
	delete(body, "thinking")
	delete(body, "reasoning_effort")
	delete(body, "reasoning")
	delete(body, "thinkingConfig")
	delete(body, "enable_thinking")
	delete(body, "thinking_budget")
	delete(body, "output_config")
	if gc := getMap(body, "generationConfig"); gc != nil {
		delete(gc, "thinkingConfig")
	}
	if request := getMap(body, "request"); request != nil {
		if gc := getMap(request, "generationConfig"); gc != nil {
			delete(gc, "thinkingConfig")
		}
	}
	if params := getMap(body, "params"); params != nil {
		delete(params, "reasoning_effort")
		delete(params, "thinking")
	}
}

func isClaudeAdaptiveModel(model string) bool {
	return claudeAdaptiveModelRe.MatchString(strings.ToLower(model))
}

func resolveThinkingFormat(targetFormat, model string) string {
	switch targetFormat {
	case "claude":
		if isClaudeAdaptiveModel(model) {
			return "claude-adaptive"
		}
		return "claude-budget"
	case "gemini":
		return "gemini-budget"
	default:
		return "openai"
	}
}

func thinkingToBudget(cfg map[string]any) (int, bool) {
	switch getString(cfg, "mode") {
	case "budget":
		if budget, ok := asFloat(cfg["budget"]); ok {
			return int(budget), true
		}
	case "level":
		if budget, ok := levelToBudget[getString(cfg, "level")]; ok {
			return budget, true
		}
	case "auto":
		return -1, true
	}
	return 0, false
}

func budgetToLevel(budget int) string {
	switch {
	case budget <= 0:
		return ""
	case budget <= 768:
		return "minimal"
	case budget <= 4096:
		return "low"
	case budget <= 16384:
		return "medium"
	case budget <= 28672:
		return "high"
	case budget <= 80384:
		return "xhigh"
	default:
		return "max"
	}
}

func thinkingToLevel(cfg map[string]any) string {
	switch getString(cfg, "mode") {
	case "level":
		return getString(cfg, "level")
	case "budget":
		if budget, ok := asFloat(cfg["budget"]); ok {
			if level := budgetToLevel(int(budget)); level != "" {
				return level
			}
		}
		return "medium"
	case "auto":
		return "auto"
	}
	return ""
}

func normalizeOpenAILevel(level string) string {
	if level != "max" && level != "ultra" {
		return level
	}
	return "xhigh"
}

func applyThinking(targetFormat, model string, body map[string]any, intent map[string]any) map[string]any {
	if body == nil {
		return body
	}
	cleanModel, override := parseModelSuffix(model)
	cfg := override
	if cfg == nil {
		cfg = intent
	}
	if cfg == nil {
		cfg = extractThinking(body)
	}
	if cfg == nil {
		return body
	}

	format := resolveThinkingFormat(targetFormat, cleanModel)
	display := ""
	if thinking, ok := body["thinking"].(map[string]any); ok {
		display, _ = thinking["display"].(string)
	}
	if display == "" {
		display, _ = cfg["display"].(string)
	}
	stripAllThinking(body)

	none := getString(cfg, "mode") == "none"
	switch format {
	case "openai":
		if none {
			body["reasoning_effort"] = "none"
			return body
		}
		if level := thinkingToLevel(cfg); level != "" {
			body["reasoning_effort"] = normalizeOpenAILevel(level)
		}
	case "claude-adaptive":
		if none {
			body["thinking"] = map[string]any{"type": "disabled"}
			return body
		}
		level := thinkingToLevel(cfg)
		thinking := map[string]any{"type": "adaptive"}
		if display != "" {
			thinking["display"] = display
		}
		body["thinking"] = thinking
		effort := level
		switch level {
		case "auto":
			effort = "high"
		case "minimal":
			effort = "low"
		case "xhigh", "max":
			effort = "high"
		}
		if effort != "" {
			body["output_config"] = map[string]any{"effort": effort}
		}
	case "claude-budget":
		if none {
			body["thinking"] = map[string]any{"type": "disabled"}
			return body
		}
		budget, ok := thinkingToBudget(cfg)
		thinking := map[string]any{"type": "enabled"}
		if ok && budget != -1 {
			if budget <= 0 {
				budget = 8192
			}
			thinking["budget_tokens"] = budget
		}
		if display != "" {
			thinking["display"] = display
		}
		body["thinking"] = thinking
	case "gemini-budget":
		if none {
			setGeminiThinkingConfig(body, map[string]any{"thinkingBudget": 0, "includeThoughts": false})
			return body
		}
		budget, ok := thinkingToBudget(cfg)
		if !ok {
			budget = -1
		}
		setGeminiThinkingConfig(body, map[string]any{"thinkingBudget": budget, "includeThoughts": true})
	}
	return body
}

func setGeminiThinkingConfig(body map[string]any, thinkingConfig map[string]any) {
	var generationConfig map[string]any
	if request := getMap(body, "request"); request != nil {
		generationConfig = getMap(request, "generationConfig")
		if generationConfig == nil {
			generationConfig = map[string]any{}
			request["generationConfig"] = generationConfig
		}
	} else {
		generationConfig = getMap(body, "generationConfig")
		if generationConfig == nil {
			generationConfig = map[string]any{}
			body["generationConfig"] = generationConfig
		}
	}
	generationConfig["thinkingConfig"] = thinkingConfig
}
