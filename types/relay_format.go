package types

type RelayFormat string

const (
	RelayFormatOpenAI                    RelayFormat = "openai"
	RelayFormatClaude                                = "claude"
	RelayFormatGemini                                = "gemini"
	RelayFormatOpenAIResponses                       = "openai_responses"
	RelayFormatOpenAIResponsesCompaction             = "openai_responses_compaction"
	RelayFormatOpenAIAudio                           = "openai_audio"
	RelayFormatOpenAIImage                           = "openai_image"
	RelayFormatOpenAIRealtime                        = "openai_realtime"
	RelayFormatAliTTS                                = "ali_tts"
	RelayFormatRerank                                = "rerank"
	RelayFormatDecisions                             = "decisions"
	RelayFormatDeepSeekTool                          = "deepseek_tool"
	RelayFormatEmbedding                             = "embedding"

	RelayFormatTask    = "task"
	RelayFormatMjProxy = "mj_proxy"
)

func (f RelayFormat) IsWebSocket() bool {
	return f == RelayFormatOpenAIRealtime || f == RelayFormatAliTTS
}
