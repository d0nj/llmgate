package translate

import (
	"encoding/json"
	"strings"
)

func marshalIndent(value any) string {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return "{}"
	}
	return string(data)
}

func joinStrings(values []string, separator string) string {
	return strings.Join(values, separator)
}

func isHTTPURL(url string) bool {
	return strings.HasPrefix(url, "http://") || strings.HasPrefix(url, "https://")
}

func stringsTrim(text string) string {
	return strings.TrimSpace(text)
}
