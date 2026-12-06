package types

type Format string

const (
	FormatOpenAI          Format = "openai"
	FormatClaude          Format = "claude"
	FormatGemini          Format = "gemini"
	FormatOpenAIResponses Format = "openai-responses"
)
