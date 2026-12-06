package gateway

import (
	"strings"

	"llmgate/internal/provider"
	"llmgate/internal/types"
)

func providerToolsPresent(body map[string]any) bool {
	if tools, ok := body["tools"].([]any); ok {
		for _, raw := range tools {
			tool, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			toolType, _ := tool["type"].(string)
			if toolType != "" && !strings.EqualFold(toolType, "function") {
				return true
			}
		}
	}
	for _, key := range []string{"mcp_servers", "container"} {
		switch value := body[key].(type) {
		case nil:
		case []any:
			if len(value) > 0 {
				return true
			}
		case map[string]any:
			if len(value) > 0 {
				return true
			}
		case string:
			if strings.TrimSpace(value) != "" {
				return true
			}
		default:
			return true
		}
	}
	return false
}

func rejectProviderTools(routes []*provider.Route, body map[string]any, allow bool) bool {
	if allow {
		return false
	}
	if !providerToolsPresent(body) {
		return false
	}
	for _, route := range routes {
		if route != nil && route.Target == types.FormatClaude {
			return true
		}
	}
	return false
}
