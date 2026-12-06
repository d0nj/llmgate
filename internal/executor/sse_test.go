package executor

import (
	"errors"
	"strings"
	"testing"
)

func TestReadOpenAIStreamEnforcesMergedCap(t *testing.T) {
	previous := maxMergedBytes
	maxMergedBytes = 1024
	defer func() { maxMergedBytes = previous }()

	cases := []struct {
		name   string
		stream string
	}{
		{
			name:   "content",
			stream: "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"" + strings.Repeat("a", 512) + "\"}}]}\n\n",
		},
		{
			name:   "tool arguments",
			stream: "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"function\":{\"arguments\":\"" + strings.Repeat("a", 512) + "\"}}]}}]}\n\n",
		},
		{
			name:   "tool id",
			stream: "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"" + strings.Repeat("i", 2048) + "\",\"function\":{\"name\":\"f\"}}]}}]}\n\n",
		},
		{
			name:   "tool name",
			stream: "data: {\"choices\":[{\"index\":0,\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"i\",\"function\":{\"name\":\"" + strings.Repeat("n", 2048) + "\"}}]}}]}\n\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ReadOpenAIStream(strings.NewReader(strings.Repeat(tc.stream, 4)))
			if !errors.Is(err, errResponseTooLarge) {
				t.Fatalf("err = %v, want %v", err, errResponseTooLarge)
			}
		})
	}
}
