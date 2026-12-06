package translate

import (
	"regexp"
	"strings"
)

var (
	anthropicEmailPattern = regexp.MustCompile(`(?i)^[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}$`)
	anthropicPhonePattern = regexp.MustCompile(`^\+?[\d\s()\-]{7,}$`)
)

func validAnthropicUserID(value any) string {
	text, ok := value.(string)
	if !ok {
		return ""
	}
	text = strings.TrimSpace(text)
	if text == "" || anthropicEmailPattern.MatchString(text) || anthropicPhonePattern.MatchString(text) {
		return ""
	}
	return text
}

func stopSequenceList(value any, limit int) []any {
	var values []any
	switch typed := value.(type) {
	case string:
		values = []any{typed}
	case []string:
		for _, item := range typed {
			values = append(values, item)
		}
	case []any:
		values = typed
	default:
		return nil
	}

	result := make([]any, 0, len(values))
	for _, raw := range values {
		text, ok := raw.(string)
		if !ok || strings.TrimSpace(text) == "" {
			continue
		}
		result = append(result, text)
		if limit > 0 && len(result) >= limit {
			break
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func claudeResponseFormat(body map[string]any) map[string]any {
	format := getMap(body, "output_format")
	if format == nil {
		format = getMap(getMap(body, "output_config"), "format")
	}
	if format == nil || getString(format, "type") != "json_schema" {
		return nil
	}
	schema := format["schema"]
	if schema == nil {
		return nil
	}
	name := getString(format, "name")
	if name == "" {
		name = "structured_output"
	}
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   name,
			"schema": schema,
			"strict": false,
		},
	}
}

func responsesTextFormat(format any) map[string]any {
	object := asMap(format)
	if object == nil {
		return nil
	}
	switch getString(object, "type") {
	case "json_object":
		return map[string]any{"type": "json_object"}
	case "json_schema":
		schema := getMap(object, "json_schema")
		if schema == nil {
			return nil
		}
		name := getString(schema, "name")
		if name == "" {
			name = "structured_output"
		}
		result := map[string]any{
			"type":   "json_schema",
			"name":   name,
			"schema": schema["schema"],
		}
		if present(schema, "strict") {
			result["strict"] = schema["strict"]
		}
		return result
	}
	return nil
}

func chatResponseFormatFromResponses(text any) map[string]any {
	object := asMap(text)
	if object == nil {
		return nil
	}
	format := getMap(object, "format")
	if format == nil {
		return nil
	}
	switch getString(format, "type") {
	case "json_object":
		return map[string]any{"type": "json_object"}
	case "json_schema":
		name := getString(format, "name")
		if name == "" {
			name = "structured_output"
		}
		return map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   name,
				"schema": format["schema"],
				"strict": defaultIfNil(format["strict"], false),
			},
		}
	}
	return nil
}

func responsesToolChoice(choice any) any {
	if choice == nil {
		return nil
	}
	if text, ok := choice.(string); ok {
		return text
	}
	object := asMap(choice)
	if object == nil {
		return nil
	}
	switch getString(object, "type") {
	case "auto", "none", "required":
		return getString(object, "type")
	case "function":
		if name := getString(getMap(object, "function"), "name"); name != "" {
			return map[string]any{"type": "function", "name": name}
		}
		if name := getString(object, "name"); name != "" {
			return map[string]any{"type": "function", "name": name}
		}
		return "required"
	case "custom":
		if name := getString(getMap(object, "custom"), "name"); name != "" {
			return map[string]any{"type": "custom", "name": name}
		}
		if name := getString(object, "name"); name != "" {
			return map[string]any{"type": "custom", "name": name}
		}
		return "required"
	case "tool", "any":
		return "required"
	}
	return choice
}

func chatToolChoiceFromResponses(choice any) any {
	if choice == nil {
		return nil
	}
	if text, ok := choice.(string); ok {
		return text
	}
	object := asMap(choice)
	if object == nil {
		return nil
	}
	switch getString(object, "type") {
	case "auto", "none", "required":
		return getString(object, "type")
	case "function":
		name := getString(object, "name")
		if name == "" {
			name = getString(getMap(object, "function"), "name")
		}
		if name == "" {
			return "required"
		}
		return map[string]any{"type": "function", "function": map[string]any{"name": name}}
	case "custom":
		name := getString(object, "name")
		if name == "" {
			name = getString(getMap(object, "custom"), "name")
		}
		if name == "" {
			return "required"
		}
		return map[string]any{"type": "function", "function": map[string]any{"name": name}}
	case "tool", "any":
		return "required"
	}
	return choice
}

func geminiToolConfig(choice any) map[string]any {
	if choice == nil {
		return nil
	}
	mode := "AUTO"
	names := []any{}

	if text, ok := choice.(string); ok {
		switch text {
		case "none":
			mode = "NONE"
		case "required":
			mode = "ANY"
		case "auto":
			mode = "AUTO"
		default:
			return nil
		}
	} else if object := asMap(choice); object != nil {
		switch getString(object, "type") {
		case "auto":
			mode = "AUTO"
		case "none":
			mode = "NONE"
		case "required", "any":
			mode = "ANY"
		case "tool":
			mode = "ANY"
		case "function":
			name := getString(getMap(object, "function"), "name")
			if name == "" {
				name = getString(object, "name")
			}
			if name == "" {
				mode = "ANY"
			} else {
				mode = "ANY"
				names = append(names, name)
			}
		default:
			return nil
		}
	} else {
		return nil
	}

	config := map[string]any{"mode": mode}
	if len(names) > 0 {
		config["allowedFunctionNames"] = names
	}
	return map[string]any{"functionCallingConfig": config}
}

func geminiToolChoice(config map[string]any) any {
	callConfig := getMap(config, "functionCallingConfig")
	if callConfig == nil {
		return nil
	}
	switch strings.ToUpper(getString(callConfig, "mode")) {
	case "NONE":
		return "none"
	case "ANY":
		names := getSlice(callConfig, "allowedFunctionNames")
		if len(names) == 1 {
			if name, ok := names[0].(string); ok && name != "" {
				return map[string]any{"type": "function", "function": map[string]any{"name": name}}
			}
		}
		return "required"
	case "AUTO":
		return "auto"
	}
	return nil
}

func applyGeminiResponseFormat(config map[string]any, format any) {
	object := asMap(format)
	if object == nil {
		return
	}
	switch getString(object, "type") {
	case "json_object":
		config["responseMimeType"] = "application/json"
	case "json_schema":
		schema := getMap(object, "json_schema")
		if schema == nil {
			return
		}
		config["responseMimeType"] = "application/json"
		config["responseSchema"] = sanitizeGeminiSchema(schema["schema"])
	}
}

func geminiResponseFormat(config map[string]any) map[string]any {
	mimeType := strings.ToLower(getString(config, "responseMimeType"))
	if !strings.Contains(mimeType, "json") {
		return nil
	}
	if schema := config["responseSchema"]; schema != nil {
		return map[string]any{
			"type": "json_schema",
			"json_schema": map[string]any{
				"name":   "response",
				"schema": schema,
				"strict": false,
			},
		}
	}
	return map[string]any{"type": "json_object"}
}

func sanitizeGeminiSchema(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		result := make(map[string]any, len(typed))
		for key, item := range typed {
			switch key {
			case "additionalProperties", "$schema", "$id", "strict", "title", "default", "examples":
				continue
			case "properties":
				properties := map[string]any{}
				for name, property := range asMap(item) {
					properties[name] = sanitizeGeminiSchema(property)
				}
				result[key] = properties
			case "items", "anyOf", "oneOf", "allOf", "not":
				result[key] = sanitizeGeminiSchema(item)
			default:
				result[key] = item
			}
		}
		return result
	case []any:
		result := make([]any, len(typed))
		for index, item := range typed {
			result[index] = sanitizeGeminiSchema(item)
		}
		return result
	default:
		return value
	}
}
