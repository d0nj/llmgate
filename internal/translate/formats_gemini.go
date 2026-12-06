package translate

import (
	"strings"
)

var defaultSafetySettings = []any{
	map[string]any{"category": "HARM_CATEGORY_HATE_SPEECH", "threshold": "OFF"},
	map[string]any{"category": "HARM_CATEGORY_DANGEROUS_CONTENT", "threshold": "OFF"},
	map[string]any{"category": "HARM_CATEGORY_SEXUALLY_EXPLICIT", "threshold": "OFF"},
	map[string]any{"category": "HARM_CATEGORY_HARASSMENT", "threshold": "OFF"},
	map[string]any{"category": "HARM_CATEGORY_CIVIC_INTEGRITY", "threshold": "OFF"},
}

func extractTextContent(content any, separator ...string) string {
	sep := ""
	if len(separator) > 0 {
		sep = separator[0]
	}
	if text, ok := content.(string); ok {
		return text
	}
	if parts, ok := content.([]any); ok {
		texts := make([]string, 0, len(parts))
		for _, raw := range parts {
			part := asMap(raw)
			if getString(part, "type") != OpenAIBlockText {
				continue
			}
			if text, ok := part["text"].(string); ok {
				texts = append(texts, text)
			}
		}
		return strings.Join(texts, sep)
	}
	return ""
}

func remoteImageMimeType(url string) string {
	lower := strings.ToLower(url)
	cut := strings.IndexAny(lower, "?#")
	if cut >= 0 {
		lower = lower[:cut]
	}
	switch {
	case strings.HasSuffix(lower, ".jpg"), strings.HasSuffix(lower, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(lower, ".webp"):
		return "image/webp"
	case strings.HasSuffix(lower, ".gif"):
		return "image/gif"
	case strings.HasSuffix(lower, ".bmp"):
		return "image/bmp"
	default:
		return DefaultImageMime
	}
}

func inlineDataFromDataURI(url string) map[string]any {
	comma := strings.Index(url, ",")
	if comma < 0 {
		return nil
	}
	mimePart := url[len("data:"):comma]
	mimeType := strings.Split(mimePart, ";")[0]
	return map[string]any{"mime_type": mimeType, "data": url[comma+1:]}
}

func convertOpenAIContentToParts(content any) []any {
	parts := []any{}
	if text, ok := content.(string); ok {
		parts = append(parts, map[string]any{"text": text})
		return parts
	}
	items, ok := content.([]any)
	if !ok {
		return parts
	}
	for _, raw := range items {
		item := asMap(raw)
		if item == nil {
			continue
		}
		switch getString(item, "type") {
		case OpenAIBlockText:
			parts = append(parts, map[string]any{"text": item["text"]})
		case OpenAIBlockImageURL:
			image := getMap(item, "image_url")
			url := getString(image, "url")
			if strings.HasPrefix(url, "data:") {
				if inline := inlineDataFromDataURI(url); inline != nil {
					parts = append(parts, map[string]any{"inlineData": inline})
				}
			} else if strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://") {
				parts = append(parts, map[string]any{
					"fileData": map[string]any{"fileUri": url, "mimeType": remoteImageMimeType(url)},
				})
			}
		case OpenAIBlockInputAudio:
			audio := getMap(item, "input_audio")
			data, ok := audio["data"].(string)
			if !ok || data == "" {
				continue
			}
			format := getString(audio, "format")
			if format == "" {
				format = "wav"
			}
			mimeType := "audio/" + format
			if format == "mp3" {
				mimeType = "audio/mpeg"
			}
			parts = append(parts, map[string]any{"inlineData": map[string]any{"mime_type": mimeType, "data": data}})
		case OpenAIBlockAudioURL:
			audio := getMap(item, "audio_url")
			url := getString(audio, "url")
			if strings.HasPrefix(url, "data:") {
				if inline := inlineDataFromDataURI(url); inline != nil {
					parts = append(parts, map[string]any{"inlineData": inline})
				}
			}
		case OpenAIBlockFile:
			file := getMap(item, "file")
			url := getString(file, "file_data")
			if strings.HasPrefix(url, "data:") {
				if inline := inlineDataFromDataURI(url); inline != nil {
					parts = append(parts, map[string]any{"inlineData": inline})
				}
			}
		}
	}
	return parts
}

func normalizeGeminiContents(contents []any) []any {
	out := []any{}
	for _, raw := range contents {
		content := asMap(raw)
		if content == nil || getString(content, "role") == "" {
			continue
		}
		parts, ok := content["parts"].([]any)
		if !ok {
			continue
		}
		filtered := make([]any, 0, len(parts))
		for _, rawPart := range parts {
			part := asMap(rawPart)
			if part == nil || len(part) == 0 {
				continue
			}
			filtered = append(filtered, part)
		}
		if len(filtered) == 0 {
			continue
		}
		var last map[string]any
		if len(out) > 0 {
			last = asMap(out[len(out)-1])
		}
		if last != nil && getString(last, "role") == getString(content, "role") {
			existing := getSlice(last, "parts")
			last["parts"] = append(existing, filtered...)
		} else {
			out = append(out, map[string]any{
				"role":  content["role"],
				"parts": append([]any{}, filtered...),
			})
		}
	}
	if len(out) > 0 && getString(asMap(out[0]), "role") != GeminiRoleUser {
		out = append([]any{map[string]any{"role": GeminiRoleUser, "parts": []any{map[string]any{"text": "..."}}}}, out...)
	}
	if len(out) > 0 {
		last := asMap(out[len(out)-1])
		if getString(last, "role") == GeminiRoleModel {
			responses := []any{}
			for _, rawPart := range getSlice(last, "parts") {
				part := asMap(rawPart)
				call := getMap(part, "functionCall")
				if call == nil {
					continue
				}
				fr := map[string]any{
					"name":     defaultString(call["name"], "tool"),
					"response": map[string]any{"result": "Continue."},
				}
				if id, ok := call["id"].(string); ok && id != "" {
					fr["id"] = id
				}
				responses = append(responses, map[string]any{"functionResponse": fr})
			}
			if len(responses) > 0 {
				out = append(out, map[string]any{"role": GeminiRoleUser, "parts": responses})
			} else {
				out = append(out, map[string]any{"role": GeminiRoleUser, "parts": []any{map[string]any{"text": "Continue."}}})
			}
		}
	}
	return out
}

func defaultString(value any, fallback string) string {
	if text, ok := value.(string); ok && text != "" {
		return text
	}
	return fallback
}
