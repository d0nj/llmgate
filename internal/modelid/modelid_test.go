package modelid

import "testing"

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"  GPT-4.1  ":                "gpt-4.1",
		"claude-sonnet-4-20250514":   "claude-sonnet-4",
		"claude-sonnet-4-2025-05-14": "claude-sonnet-4",
		"claude-sonnet-4_20250514":   "claude-sonnet-4",
		"claude-sonnet-4 2025-05-14": "claude-sonnet-4",
		"gemini-2.5-pro":             "gemini-2.5-pro",
		"gpt-4o-2024-08-06-preview":  "gpt-4o-2024-08-06-preview",
		"qwen3-coder-20250514-extra": "qwen3-coder-20250514-extra",
		"":                           "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCandidates(t *testing.T) {
	got := Candidates("  OpenAI/GPT-4_1-20250514  ")
	want := map[string]bool{
		"OpenAI/GPT-4_1-20250514": true,
		"openai/gpt-4_1-20250514": true,
		"OpenAI/GPT-4_1":          true,
		"openai/gpt-4_1":          true,
		"openai/gpt-4.1":          true,
		"openai/gpt-4-1":          true,
		"gpt-4_1-20250514":        true,
		"gpt-4_1":                 true,
		"gpt-4.1":                 true,
		"gpt-4-1":                 true,
	}
	for _, candidate := range got {
		delete(want, candidate)
	}
	if len(want) != 0 {
		t.Errorf("Candidates missing %v in %v", want, got)
	}
	if got[0] != "OpenAI/GPT-4_1-20250514" {
		t.Errorf("first candidate = %q, want raw", got[0])
	}
	seen := map[string]bool{}
	for _, candidate := range got {
		if candidate == "" {
			t.Error("empty candidate")
		}
		if seen[candidate] {
			t.Errorf("duplicate candidate %q", candidate)
		}
		seen[candidate] = true
	}
	if Candidates("") != nil {
		t.Error("empty model should have no candidates")
	}
}

func TestEqual(t *testing.T) {
	cases := []struct {
		a    string
		b    string
		want bool
	}{
		{"gpt-4-1", "gpt-4.1", true},
		{"gpt-4-1-20250514", "gpt-4.1", true},
		{"claude-sonnet-4-20250514", "claude-sonnet-4", true},
		{"claude-sonnet-4_2025_05_14", "claude-sonnet-4", true},
		{"openai/gpt-4o", "gpt-4o", true},
		{"openrouter/qwen/qwen4-max", "qwen/qwen4-max", true},
		{"models/gemini-2.5-pro", "gemini-2.5-pro", true},
		{"google/models/gemini-2.5-pro-2025-05-06", "gemini-2.5-pro", true},
		{"openai/GPT-4O", "gpt-4o", true},
		{"gpt-4o", "gpt-4o-mini", false},
		{"llama-3.3-70b", "llama-3.3-70b-instruct", false},
		{"qwen4-max", "qwen4", false},
		{"gpt-4o", "", false},
	}
	for _, tc := range cases {
		if got := Equal(tc.a, tc.b); got != tc.want {
			t.Errorf("Equal(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
		if got := Equal(tc.b, tc.a); got != tc.want {
			t.Errorf("Equal(%q, %q) = %v, want %v", tc.b, tc.a, got, tc.want)
		}
	}
}
