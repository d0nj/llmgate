package translate

const (
	RoleUser      = "user"
	RoleAssistant = "assistant"
	RoleTool      = "tool"
	RoleSystem    = "system"
	RoleDeveloper = "developer"

	GeminiRoleUser  = "user"
	GeminiRoleModel = "model"
)

const (
	OpenAIBlockText       = "text"
	OpenAIBlockImageURL   = "image_url"
	OpenAIBlockImage      = "image"
	OpenAIBlockInputAudio = "input_audio"
	OpenAIBlockAudioURL   = "audio_url"
	OpenAIBlockFile       = "file"
	OpenAIBlockFunction   = "function"
)

const (
	ClaudeBlockText                = "text"
	ClaudeBlockImage               = "image"
	ClaudeBlockDocument            = "document"
	ClaudeBlockToolUse             = "tool_use"
	ClaudeBlockToolResult          = "tool_result"
	ClaudeBlockToolReference       = "tool_reference"
	ClaudeBlockContainerUpload     = "container_upload"
	ClaudeBlockThinking            = "thinking"
	ClaudeBlockRedactedThinking    = "redacted_thinking"
	ClaudeBlockServerToolUse       = "server_tool_use"
	ClaudeBlockWebSearchToolResult = "web_search_tool_result"
)

const (
	ResponsesItemMessage           = "message"
	ResponsesItemFunctionCall      = "function_call"
	ResponsesItemFunctionCallOut   = "function_call_output"
	ResponsesItemCustomToolCall    = "custom_tool_call"
	ResponsesItemCustomToolCallOut = "custom_tool_call_output"
	ResponsesItemAdditionalTools   = "additional_tools"
	ResponsesItemReasoning         = "reasoning"
	ResponsesItemOutputText        = "output_text"
	ResponsesItemInputText         = "input_text"
	ResponsesItemInputImage        = "input_image"
	ResponsesItemSummaryText       = "summary_text"
)

const (
	OpenAIFinishStop          = "stop"
	OpenAIFinishLength        = "length"
	OpenAIFinishToolCalls     = "tool_calls"
	OpenAIFinishContentFilter = "content_filter"
)

const (
	ClaudeStopEndTurn      = "end_turn"
	ClaudeStopMaxTokens    = "max_tokens"
	ClaudeStopToolUse      = "tool_use"
	ClaudeStopStopSequence = "stop_sequence"
	ClaudeStopRefusal      = "refusal"
)

const (
	GeminiFinishStop              = "STOP"
	GeminiFinishMaxTokens         = "MAX_TOKENS"
	GeminiFinishSafety            = "SAFETY"
	GeminiFinishRecitation        = "RECITATION"
	GeminiFinishBlocklist         = "BLOCKLIST"
	GeminiFinishProhibitedContent = "PROHIBITED_CONTENT"
)

const (
	ClaudeEventMessageStart      = "message_start"
	ClaudeEventContentBlockStart = "content_block_start"
	ClaudeEventContentBlockDelta = "content_block_delta"
	ClaudeEventContentBlockStop  = "content_block_stop"
	ClaudeEventMessageDelta      = "message_delta"
	ClaudeEventMessageStop       = "message_stop"

	ClaudeDeltaText      = "text_delta"
	ClaudeDeltaInputJSON = "input_json_delta"
	ClaudeDeltaThinking  = "thinking_delta"
)

const (
	ResponsesEventOutputItemAdded          = "response.output_item.added"
	ResponsesEventOutputItemDone           = "response.output_item.done"
	ResponsesEventOutputTextDelta          = "response.output_text.delta"
	ResponsesEventOutputTextDone           = "response.output_text.done"
	ResponsesEventContentPartAdded         = "response.content_part.added"
	ResponsesEventContentPartDone          = "response.content_part.done"
	ResponsesEventReasoningSummaryPartAdd  = "response.reasoning_summary_part.added"
	ResponsesEventReasoningSummaryPartDone = "response.reasoning_summary_part.done"
	ResponsesEventReasoningSummaryTextAdd  = "response.reasoning_summary_text.delta"
	ResponsesEventReasoningSummaryTextDone = "response.reasoning_summary_text.done"
	ResponsesEventFunctionCallArgsDelta    = "response.function_call_arguments.delta"
	ResponsesEventFunctionCallArgsDone     = "response.function_call_arguments.done"
	ResponsesEventCustomToolInputDelta     = "response.custom_tool_call_input.delta"
	ResponsesEventCustomToolInputDone      = "response.custom_tool_call_input.done"
	ResponsesEventCreated                  = "response.created"
	ResponsesEventInProgress               = "response.in_progress"
	ResponsesEventCompleted                = "response.completed"
	ResponsesEventDone                     = "response.done"
	ResponsesEventFailed                   = "response.failed"
	ResponsesEventError                    = "error"
)

const (
	ModelFallback    = "unknown"
	DefaultImageMime = "image/png"

	DefaultMaxTokens = 64000
	DefaultMinTokens = 32000

	ClaudeSystemPrompt = "You are Claude Code, Anthropic's official CLI for Claude."

	DefaultThinkingAGSignature = "EuwGCukGAXLI2nxwZIq54WWSoL/YN0P3TsDZ7zRnLi8g0S4aVr2HUGxvaHKySuY6HAVzcE0GPGjXrytLIldxthSvfxgUlJh6Qa9Z+Oj5QZBlYdg6HaJ6yuY5R7waE6rdwBsRf7Ft2j3DJ9rMi9qhWFqApewYtPhls3VHtuvND3l8Rm09+lbAXQs6KKWEWrxNLKTBkfpMgXhRERc/TQRMZu1twAablm6/Zk1tsYRvfWKLsNbeKF+CCojJdXJKvnR/8Ouuoa+Y2Ti20hcW7aZIIjZDFYPU//k6Ybmhg69J/imbFai2ckhfLaisqdDkdoIiBJScTOUvYqP6AE9d4MsydSC+UlhIMk4hoP76R8vUSCZRMkjOaDXstf/QoVZKbt94wyRZgAJ1G0BqI8L5ow86kLpA4wJEtxsRGymOE4bKUvApveBakYDNM9APkf+LbtbzWSseGjoZcSlycF9iN8Q2XNYKRrHbv3Lr5Y8JjdH/5y/6SHkNehTEZugaeGnSPSyCTWto1kQgHpxdWmhkLfJGNUGLmue7Mesj4TSms4J33mRpYVhNB/J333FCqIP0hr/E7BkkjEn7yZ4X7SQlh+xKPurapsnHRwiKmtsilmEFrnTE9iQr+pMr6M29qqFNv1tr5yumbaJw8JW9sB15tNsRv+dW6BjNanbsKz7HCgKUBc8tGy+7YuhXzAfViyRefcjK7eZW0Fbyt7AbybJTKz78W8NH7ye6LAwzOebXpeZ4D43fNIt8bKh26qgduSQv/7o+pAflkuqHZ99YWgHQ8h8OkZFi3eOiSYjsjhdZ/czWOdoPI/OnqIldzMPF5YlrKBLFX8VhRKVmqgsmWf5PHGulHhMkVlS+XG2UIseGy69ARa93D78Gsa+1n1kJr7EEB7Rh+27vUMxVYLdz1yMSvE5nalTAlg/ZeG8+XQ0cHuAI3KbQpHW2Q++RdXfm5JzD5WdJZUU+Zn8t8UUn85BH4RxZLeE0qJikgSsKoYVBc6YhiMjhPgkR95ReimY4Z0xCJdRo1gjexOFeODZMpQF6Yxnoic7IrdgsFA3iePTbFnPp3IAM1fAThWhXJUn3QInUOTd5o1qmTmn6REbL15g/JQNl+dqUoPkhleeb2V3kjqp1okmO3wMZbPknR3S1LZNmlS72/iBQUm+n2b/RCn4PjmM2"
)

var validOpenAIContentTypes = []string{
	OpenAIBlockText, OpenAIBlockImageURL, OpenAIBlockImage, OpenAIBlockInputAudio, OpenAIBlockAudioURL, OpenAIBlockFile,
}
