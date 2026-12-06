package translate

type ToolCallState struct {
	ID            string
	Name          string
	BlockIndex    int
	ToolCallIndex int
	Arguments     string
	Function      map[string]any
}

type State struct {
	MessageID        string
	Model            string
	TextBlockStarted bool
	TextBlockIndex   int
	TextBlockClosed  bool

	ThinkingBlockStarted bool
	ThinkingBlockIndex   int

	NextBlockIndex   int
	MessageStartSent bool

	ToolCalls         map[int]*ToolCallState
	ToolArgBuffers    map[int]string
	StreamToolCallIDs map[int]string

	FinishReason     string
	FinishReasonSent bool
	Usage            map[string]any

	Seq                  int
	ResponseID           string
	Created              int64
	Started              bool
	MsgTextBuf           map[int]string
	MsgItemAdded         map[int]bool
	MsgContentAdded      map[int]bool
	MsgItemDone          map[int]bool
	ReasoningID          string
	ReasoningIndex       int
	ReasoningBuf         string
	ReasoningPartAdded   bool
	ReasoningDone        bool
	InThinking           bool
	FuncArgsBuf          map[int]string
	FuncNames            map[int]string
	FuncCallIDs          map[int]string
	FuncItemAdded        map[int]bool
	FuncArgsDone         map[int]bool
	FuncItemDone         map[int]bool
	CustomToolNames      map[string]bool
	ResponsesUsage       map[string]any
	CompletionPending    bool
	CompletedSent        bool
	CompletedOutputItems map[int]map[string]any

	ChatID              string
	ToolCallIndex       int
	CurrentToolCallID   string
	RespToolChatIndex   map[string]int
	RespToolArgsEmitted map[int]bool

	FunctionIndex           int
	GeminiToolCallCount     int
	PendingThoughtSignature string

	ServerToolBlockIndex int
	UpstreamFormat       string
	ToolNameMap          map[string]string
	Error                map[string]any
}

func NewState(source string) *State {
	state := &State{
		ToolCalls:            map[int]*ToolCallState{},
		ToolArgBuffers:       map[int]string{},
		StreamToolCallIDs:    map[int]string{},
		MsgTextBuf:           map[int]string{},
		MsgItemAdded:         map[int]bool{},
		MsgContentAdded:      map[int]bool{},
		MsgItemDone:          map[int]bool{},
		FuncArgsBuf:          map[int]string{},
		FuncNames:            map[int]string{},
		FuncCallIDs:          map[int]string{},
		FuncItemAdded:        map[int]bool{},
		FuncArgsDone:         map[int]bool{},
		FuncItemDone:         map[int]bool{},
		CustomToolNames:      map[string]bool{},
		CompletedOutputItems: map[int]map[string]any{},
		RespToolChatIndex:    map[string]int{},
		RespToolArgsEmitted:  map[int]bool{},
		ReasoningIndex:       -1,
		ServerToolBlockIndex: -1,
		ToolNameMap:          map[string]string{},
	}
	if source == "openai-responses" {
		state.Seq = 0
		state.ResponseID = "resp_" + intToString(int(nowMillis()))
		state.Created = nowSeconds()
	}
	return state
}
