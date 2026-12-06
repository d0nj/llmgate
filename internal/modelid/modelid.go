package modelid

import (
	"regexp"
	"strings"
)

var dateSuffix = regexp.MustCompile(`(?:[-_ ])(?:20\d{6}|20\d{2}[-_ ]\d{2}[-_ ]\d{2})$`)

func Normalize(value string) string {
	return stripDate(strings.ToLower(strings.TrimSpace(value)))
}

func Candidates(modelID string) []string {
	value := strings.TrimSpace(modelID)
	if value == "" {
		return nil
	}

	seen := map[string]bool{}
	out := make([]string, 0, 12)
	queue := make([]string, 0, 12)
	add := func(candidate string) {
		candidate = strings.TrimSpace(candidate)
		if candidate == "" || seen[candidate] {
			return
		}
		seen[candidate] = true
		out = append(out, candidate)
		queue = append(queue, candidate)
	}

	add(value)
	add(strings.ToLower(value))
	add(stripDate(value))
	add(Normalize(value))

	for i := 0; i < len(queue); i++ {
		for _, variant := range variants(queue[i]) {
			add(variant)
		}
	}
	return out
}

func Equal(a, b string) bool {
	if a == b {
		return true
	}
	left := Candidates(a)
	if len(left) == 0 {
		return false
	}
	right := Candidates(b)
	if len(right) == 0 {
		return false
	}
	set := make(map[string]bool, len(right))
	for _, candidate := range right {
		set[candidate] = true
	}
	for _, candidate := range left {
		if set[candidate] {
			return true
		}
	}
	return false
}

func variants(value string) []string {
	out := make([]string, 0, 8)
	if next := digitDashToDot(value); next != value {
		out = append(out, next)
	}
	if next := strings.ReplaceAll(value, ".", "-"); next != value {
		out = append(out, next)
	}
	if next := strings.NewReplacer("_", "-", " ", "-").Replace(value); next != value {
		out = append(out, next)
	}
	if next := stripDate(value); next != value {
		out = append(out, next)
	}
	if next := strings.ToLower(value); next != value {
		out = append(out, next)
	}
	for _, next := range prefixVariants(value) {
		if next != value {
			out = append(out, next)
		}
	}
	return out
}

func prefixVariants(value string) []string {
	slash := strings.IndexByte(value, '/')
	if slash < 0 {
		return nil
	}
	out := make([]string, 0, 3)
	out = append(out, value[slash+1:])
	if last := strings.LastIndexByte(value, '/'); last != slash {
		out = append(out, value[last+1:])
	}
	parts := strings.Split(value, "/")
	for i, part := range parts {
		if part == "models" && i+1 < len(parts) {
			out = append(out, strings.Join(parts[i+1:], "/"))
			break
		}
	}
	return out
}

func digitDashToDot(value string) string {
	bytes := []byte(value)
	changed := false
	for i := 0; i < len(bytes); i++ {
		if bytes[i] == '-' && i > 0 && i+1 < len(bytes) && isDigit(bytes[i-1]) && isDigit(bytes[i+1]) {
			bytes[i] = '.'
			changed = true
		}
	}
	if !changed {
		return value
	}
	return string(bytes)
}

func stripDate(value string) string {
	for {
		stripped := dateSuffix.ReplaceAllString(value, "")
		if stripped == value {
			return stripped
		}
		value = stripped
	}
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}
