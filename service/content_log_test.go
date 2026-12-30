package service

import (
	"bytes"
	"compress/gzip"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestExtractRequestContentAcrossProtocols(t *testing.T) {
	opts := ContentExtractOptions{MaxChars: 8192, IncludeSystemPrompt: true, IncludeReasoning: true}

	t.Run("openai_chat_strips_base64_and_extracts_tools", func(t *testing.T) {
		body := []byte(`{
			"model":"gpt-5",
			"tools":[{"type":"function","function":{"name":"read_file"}}],
			"messages":[
				{"role":"system","content":"You are a Go coding assistant."},
				{"role":"user","content":[
					{"type":"text","text":"Explain this screenshot data:image/png;base64,` + strings.Repeat("QUFB", 30) + `"},
					{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,` + strings.Repeat("QkJC", 30) + `"}}
				]},
				{"role":"assistant","content":"Checking file.","tool_calls":[{"function":{"name":"read_file","arguments":"{\"path\":\"main.go\"}"}}]},
				{"role":"tool","name":"read_file","content":"package main"}
			]
		}`)
		extracted, preview, msgCount := ExtractRequestContent(ContentLogProtocolOpenAIChat, body, opts)
		require.Equal(t, 3, msgCount)
		require.Equal(t, "You are a Go coding assistant.", extracted.System)
		require.Equal(t, []string{"read_file"}, extracted.ToolNames)
		require.Equal(t, 2, extracted.MediaSummary["image"])
		require.NotContains(t, extracted.Messages[0].Content, "base64,")
		require.Contains(t, extracted.Messages[0].Content, "[image omitted]")
		require.Len(t, extracted.Messages[1].ToolCalls, 1)
		require.Equal(t, "read_file", extracted.Messages[1].ToolCalls[0].Name)
		require.Contains(t, preview, "Explain this screenshot")
	})

	t.Run("claude_messages_thinking_and_media", func(t *testing.T) {
		body := []byte(`{
			"model":"claude-sonnet-4-6",
			"system":[{"type":"text","text":"Claude Code agent"}],
			"tools":[{"name":"Bash"}],
			"messages":[
				{"role":"user","content":[{"type":"image","source":{"type":"base64","data":"AAAA"}},{"type":"text","text":"Fix my test"}]},
				{"role":"assistant","content":[{"type":"thinking","thinking":"Inspecting error"},{"type":"tool_use","name":"Bash","input":{"cmd":"go test"}}]},
				{"role":"user","content":[{"type":"tool_result","content":"PASS"}]}
			]
		}`)
		extracted, preview, msgCount := ExtractRequestContent(ContentLogProtocolClaudeMessages, body, opts)
		require.Equal(t, 3, msgCount)
		require.Equal(t, "Claude Code agent", extracted.System)
		require.Equal(t, []string{"Bash"}, extracted.ToolNames)
		require.Equal(t, 1, extracted.MediaSummary["image"])
		require.Equal(t, "Inspecting error", extracted.Messages[1].Reasoning)
		require.Equal(t, "Bash", extracted.Messages[1].ToolCalls[0].Name)
		require.Contains(t, preview, "[tool_result] PASS")
	})

	t.Run("openai_responses", func(t *testing.T) {
		body := []byte(`{
			"model":"gpt-5.2",
			"instructions":"Be concise.",
			"tools":[{"type":"web_search"},{"type":"function","name":"lookup_order"}],
			"input":[
				{"role":"user","content":[{"type":"input_text","text":"Check order 42"}]},
				{"type":"function_call","name":"lookup_order","arguments":"{\"id\":42}"},
				{"type":"function_call_output","name":"lookup_order","output":"shipped"}
			]
		}`)
		extracted, preview, msgCount := ExtractRequestContent(ContentLogProtocolOpenAIResponses, body, opts)
		require.Equal(t, 3, msgCount)
		require.Equal(t, "Be concise.", extracted.System)
		require.Equal(t, []string{"lookup_order", "web_search"}, extracted.ToolNames)
		require.Equal(t, "Check order 42", preview)
		require.Equal(t, "tool", extracted.Messages[2].Role)
		require.Equal(t, "shipped", extracted.Messages[2].Content)
	})

	t.Run("gemini_generate_content", func(t *testing.T) {
		body := []byte(`{
			"systemInstruction":{"parts":[{"text":"Translate to English"}]},
			"tools":[{"functionDeclarations":[{"name":"glossary_lookup"}]}],
			"contents":[
				{"role":"user","parts":[{"inlineData":{"mimeType":"audio/mp3","data":"AAAA"}},{"text":"你好世界"}]},
				{"role":"model","parts":[{"thought":true,"text":"Translating greeting"},{"text":"Hello world"}]}
			]
		}`)
		extracted, preview, msgCount := ExtractRequestContent(ContentLogProtocolGemini, body, opts)
		require.Equal(t, 2, msgCount)
		require.Equal(t, "Translate to English", extracted.System)
		require.Equal(t, []string{"glossary_lookup"}, extracted.ToolNames)
		require.Equal(t, 1, extracted.MediaSummary["audio"])
		require.Equal(t, "assistant", extracted.Messages[1].Role)
		require.Equal(t, "Translating greeting", extracted.Messages[1].Reasoning)
		require.Equal(t, "Hello world", extracted.Messages[1].Content)
		require.Contains(t, preview, "你好世界")
	})
}

func TestExtractRequestBudgetPreservesOpeningAndLatestTurns(t *testing.T) {
	var msgs []string
	msgs = append(msgs, `{"role":"user","content":"FIRST_TOPIC_OPENING_PROMPT"}`)
	for i := 0; i < 15; i++ {
		msgs = append(msgs, `{"role":"assistant","content":"`+strings.Repeat("middle-noise-", 40)+`"}`)
		msgs = append(msgs, `{"role":"user","content":"`+strings.Repeat("middle-user-", 40)+`"}`)
	}
	msgs = append(msgs, `{"role":"user","content":"LATEST_ACTIVE_USER_INTENT"}`)
	body := []byte(`{"system":"` + strings.Repeat("sys-", 400) + `","messages":[` + strings.Join(msgs, ",") + `]}`)

	extracted, preview, msgCount := ExtractRequestContent(ContentLogProtocolClaudeMessages, body, ContentExtractOptions{
		MaxChars:            1800,
		IncludeSystemPrompt: true,
		IncludeReasoning:    true,
	})
	require.Equal(t, 32, msgCount)
	require.True(t, extracted.Truncated)
	require.Equal(t, "LATEST_ACTIVE_USER_INTENT", preview)
	require.NotEmpty(t, extracted.Messages)
	require.Contains(t, extracted.Messages[0].Content, "FIRST_TOPIC_OPENING_PROMPT")
	require.Equal(t, "LATEST_ACTIVE_USER_INTENT", extracted.Messages[len(extracted.Messages)-1].Content)
}

func TestStreamAccumulatorAcrossProtocols(t *testing.T) {
	opts := ContentExtractOptions{MaxChars: 4096, IncludeReasoning: true}

	t.Run("openai_chat_sse_with_pings_and_split_chunks", func(t *testing.T) {
		acc := newContentStreamAccumulator(ContentLogProtocolOpenAIChat, opts)
		stream := strings.Join([]string{
			": PING",
			"",
			`data: {"choices":[{"delta":{"reasoning_content":"Think "}}]}`,
			`data: {"choices":[{"delta":{"reasoning_content":"step."}}]}`,
			`data: {"choices":[{"delta":{"content":"Hello "}}]}`,
			`data: {"choices":[{"delta":{"content":"world!","tool_calls":[{"index":0,"function":{"name":"run","arguments":"{\"a\":"}}]}}]}`,
			`data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"1}"}}]},"finish_reason":"tool_calls"}]}`,
			"data: [DONE]",
			"",
		}, "\n")
		// Feed in awkward odd-sized slices to exercise line buffering.
		for i := 0; i < len(stream); i += 17 {
			end := min(i+17, len(stream))
			acc.FeedBytes([]byte(stream[i:end]))
		}
		resp, preview := acc.Finish()
		require.Equal(t, "Hello world!", resp.Text)
		require.Equal(t, "Think step.", resp.Reasoning)
		require.Equal(t, "tool_calls", resp.FinishReason)
		require.Len(t, resp.ToolCalls, 1)
		require.Equal(t, "run", resp.ToolCalls[0].Name)
		require.Equal(t, `{"a":1}`, resp.ToolCalls[0].Arguments)
		require.Equal(t, "Hello world!", preview)
	})

	t.Run("claude_messages_sse", func(t *testing.T) {
		acc := newContentStreamAccumulator(ContentLogProtocolClaudeMessages, opts)
		stream := strings.Join([]string{
			"event: ping",
			`data: {"type":"ping"}`,
			"",
			"event: content_block_start",
			`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			"event: content_block_delta",
			`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Plan A"}}`,
			"event: content_block_start",
			`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
			"event: content_block_delta",
			`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Answer B"}}`,
			"event: content_block_start",
			`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","name":"search"}}`,
			"event: content_block_delta",
			`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"q\":\"go\"}"}}`,
			"event: message_delta",
			`data: {"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
			"",
		}, "\n")
		acc.FeedBytes([]byte(stream))
		resp, _ := acc.Finish()
		require.Equal(t, "Plan A", resp.Reasoning)
		require.Equal(t, "Answer B", resp.Text)
		require.Equal(t, "tool_use", resp.FinishReason)
		require.Len(t, resp.ToolCalls, 1)
		require.Equal(t, "search", resp.ToolCalls[0].Name)
		require.Equal(t, `{"q":"go"}`, resp.ToolCalls[0].Arguments)
	})

	t.Run("openai_responses_sse", func(t *testing.T) {
		acc := newContentStreamAccumulator(ContentLogProtocolOpenAIResponses, opts)
		stream := strings.Join([]string{
			"event: response.reasoning_summary_text.delta",
			`data: {"type":"response.reasoning_summary_text.delta","delta":"Checking docs"}`,
			"event: response.output_text.delta",
			`data: {"type":"response.output_text.delta","delta":"Done!"}`,
			"event: response.output_item.added",
			`data: {"type":"response.output_item.added","output_index":1,"item":{"id":"fc_1","type":"function_call","name":"fetch"}}`,
			"event: response.function_call_arguments.delta",
			`data: {"type":"response.function_call_arguments.delta","item_id":"fc_1","delta":"{\"url\":\"https://example.com\"}"}`,
			"event: response.completed",
			`data: {"type":"response.completed","response":{"status":"completed"}}`,
			"",
		}, "\n")
		acc.FeedBytes([]byte(stream))
		resp, _ := acc.Finish()
		require.Equal(t, "Checking docs", resp.Reasoning)
		require.Equal(t, "Done!", resp.Text)
		require.Equal(t, "completed", resp.FinishReason)
		require.Len(t, resp.ToolCalls, 1)
		require.Equal(t, "fetch", resp.ToolCalls[0].Name)
	})

	t.Run("gemini_sse", func(t *testing.T) {
		acc := newContentStreamAccumulator(ContentLogProtocolGemini, opts)
		stream := strings.Join([]string{
			`data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"Reasoning"},{"text":"Part 1"}]}}]}`,
			`data: {"candidates":[{"content":{"parts":[{"text":" Part 2"}]},"finishReason":"STOP"}]}`,
			"",
		}, "\n")
		acc.FeedBytes([]byte(stream))
		resp, _ := acc.Finish()
		require.Equal(t, "Reasoning", resp.Reasoning)
		require.Equal(t, "Part 1 Part 2", resp.Text)
		require.Equal(t, "STOP", resp.FinishReason)
	})

	t.Run("gzip_non_stream_response", func(t *testing.T) {
		var buf bytes.Buffer
		gz := gzip.NewWriter(&buf)
		_, err := gz.Write([]byte(`{"choices":[{"message":{"content":"compressed hello"},"finish_reason":"stop"}]}`))
		require.NoError(t, err)
		require.NoError(t, gz.Close())
		resp, preview := ExtractNonStreamResponseContent(ContentLogProtocolOpenAIChat, buf.Bytes(), "gzip", opts)
		require.Equal(t, "compressed hello", resp.Text)
		require.Equal(t, "stop", resp.FinishReason)
		require.Equal(t, "compressed hello", preview)
	})
}

func TestContentCaptureDailyCapRetryAndAsyncFlush(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.RequestContentLog{}))

	restoreDB := model.SetContentLogDBForTest(db)
	oldRedis := common.RedisEnabled
	common.RedisEnabled = false
	ResetContentLogWriterForTest()
	restoreSetting := operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{
		Enabled:                 true,
		SampleRate:              100,
		MaxRecordsPerUserPerDay: 1,
		MaxRequestChars:         4096,
		MaxResponseChars:        4096,
		RecordOnlySuccess:       true,
		IncludeSystemPrompt:     true,
		IncludeReasoning:        true,
	})
	t.Cleanup(func() {
		ResetContentLogWriterForTest()
		restoreSetting()
		common.RedisEnabled = oldRedis
		restoreDB()
		_ = sqlDB.Close()
	})

	runCapture := func(reqID string, success bool, writeRetryGarbage bool) *ContentCaptureWriter {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"gpt-5","messages":[{"role":"user","content":"Hello `+reqID+`"}]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		t.Cleanup(func() { common.CleanupBodyStorage(c) })
		_, bodyErr := common.GetBodyStorage(c)
		require.NoError(t, bodyErr)

		capWriter := MaybeStartContentLogCapture(c, types.RelayFormatOpenAI, 42, "alice", "default", "gpt-5", false)
		if capWriter == nil {
			return nil
		}
		c.Writer = capWriter
		if writeRetryGarbage {
			_, _ = c.Writer.Write([]byte(`{"error":{"message":"stale attempt"}}`))
			capWriter.BeginAttempt()
		}
		c.Writer.Header().Set("Content-Type", "application/json")
		c.Writer.WriteHeader(http.StatusOK)
		_, _ = c.Writer.Write([]byte(`{"choices":[{"message":{"content":"Reply ` + reqID + `"},"finish_reason":"stop"}]}`))
		capWriter.FinalizeAndEnqueue(c, ContentLogCaptureMeta{
			RequestID:        reqID,
			UserID:           42,
			Username:         "alice",
			GroupName:        "default",
			ModelName:        "gpt-5",
			Endpoint:         "/v1/chat/completions",
			PromptTokens:     11,
			CompletionTokens: 22,
		}, success, "")
		return capWriter
	}

	// Failed attempt must NOT consume the 1/day quota when RecordOnlySuccess=true.
	require.NotNil(t, runCapture("req-fail-1", false, false))
	// Successful attempt with retry reset consumes the 1/day quota and records clean response.
	require.NotNil(t, runCapture("req-ok-1", true, true))
	// Second attempt for same user on same day is skipped by daily cap pre-check.
	require.Nil(t, runCapture("req-ok-2", true, false))

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, FlushContentLogWriter(ctx))

	_, err = model.GetRequestContentLogByRequestID(context.Background(), "req-fail-1")
	require.Error(t, err)

	stored, err := model.GetRequestContentLogByRequestID(context.Background(), "req-ok-1")
	require.NoError(t, err)
	require.Equal(t, 42, stored.UserId)
	require.Equal(t, "Hello req-ok-1", stored.RequestPreview)
	require.Equal(t, "Reply req-ok-1", stored.ResponsePreview)
	require.NotContains(t, stored.ResponseContent, "stale attempt")
	require.Equal(t, 11, stored.PromptTokens)
	require.Equal(t, 22, stored.CompletionTokens)

	stats := GetContentLogWriterStats()
	require.EqualValues(t, 1, stats.EnqueuedTotal)
	require.EqualValues(t, 1, stats.WrittenTotal)
	require.EqualValues(t, 0, stats.DroppedTotal)
}

func TestContentLogUnlimitedHistoryAndReply(t *testing.T) {
	require.Equal(t, "a 测试", compactPreviewText(" a \n\t测试 ", 4))
	require.Equal(t, "a...", compactPreviewText(" a \n\t测试 end", 4))
	opts := ContentExtractOptions{MaxChars: 0, IncludeSystemPrompt: true, IncludeReasoning: true}
	const proto = ContentLogProtocolOpenAIChat
	system := strings.Repeat("s", 8192)
	long := strings.Repeat("中文🙂", 90000)
	body, err := common.Marshal(map[string]any{"messages": []map[string]string{
		{"role": "system", "content": system},
		{"role": "user", "content": "start"},
		{"role": "assistant", "content": long},
		{"role": "user", "content": "finish"},
	}})
	require.NoError(t, err)
	req, preview, n := ExtractRequestContent(proto, body, opts)
	require.Equal(t, system, req.System)
	require.Len(t, req.Messages, 3)
	require.Equal(t, 3, n)
	require.Equal(t, long, req.Messages[1].Content)
	require.Equal(t, "finish", preview)
	require.False(t, req.Truncated)

	msg := map[string]string{"content": long, "reasoning_content": "thought"}
	encode := func(key string) []byte {
		b, err := common.Marshal(map[string]any{"choices": []map[string]any{{key: msg}}})
		require.NoError(t, err)
		return b
	}
	reply, preview := ExtractNonStreamResponseContent(proto, encode("message"), "", opts)
	require.Equal(t, long, reply.Text)
	require.Equal(t, "thought", reply.Reasoning)
	require.False(t, reply.Truncated)
	require.Len(t, []rune(preview), contentLogPreviewMaxRunes)
	a := newContentStreamAccumulator(proto, opts)
	frame := append(append([]byte("data: "), encode("delta")...), '\n', '\n')
	for i := 0; i < 3; i++ {
		a.FeedBytes(frame[:200])
		a.FeedBytes(frame[200:])
	}
	stream, _ := a.Finish()
	require.False(t, stream.Truncated)
	require.Equal(t, strings.Repeat(long, 3), stream.Text)
	require.Equal(t, "thoughtthoughtthought", stream.Reasoning)
	errReply, _ := ExtractNonStreamResponseContent(proto, []byte(`{"error":{"message":"error summary"}}`), "", opts)
	require.Equal(t, "error summary", errReply.ErrorMessage)

	opts.MaxChars = 65536
	req, _, _ = ExtractRequestContent(proto, body, opts)
	require.True(t, req.Truncated)
	reply, _ = ExtractNonStreamResponseContent(proto, encode("message"), "", opts)
	require.True(t, reply.Truncated)
	require.Len(t, []rune(reply.Text), 65536)
}

func TestContentLogUnlimitedCaptureGuards(t *testing.T) {
	const proto = ContentLogProtocolOpenAIChat
	opts := ContentExtractOptions{IncludeReasoning: true}
	a := newContentStreamAccumulator(proto, opts)
	a.appendText(strings.Repeat("x", contentLogMaxRawBodyBytes-1))
	a.appendReasoning("文")
	resp, _ := a.Finish()
	require.True(t, resp.Truncated)
	require.Empty(t, resp.Reasoning)
	a.Reset()
	a.appendText("retry")
	resp, _ = a.Finish()
	require.False(t, resp.Truncated)
	require.Equal(t, "retry", resp.Text)

	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	_, err := gz.Write([]byte(strings.Repeat("a", contentLogMaxCaptureRawBuf+1)))
	require.NoError(t, err)
	require.NoError(t, gz.Close())
	resp, _ = ExtractNonStreamResponseContent(proto, buf.Bytes(), "gzip", opts)
	require.True(t, resp.Truncated)
}

func TestContentLogUnlimitedAsyncRoundTrip(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	pool.SetMaxOpenConns(1)
	defer pool.Close()
	require.NoError(t, db.AutoMigrate(&model.RequestContentLog{}))
	defer model.SetContentLogDBForTest(db)()
	defer operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{Enabled: true, SampleRate: 100})()
	ResetContentLogWriterForTest()
	defer ResetContentLogWriterForTest()
	long := strings.Repeat("a", 1100000)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"messages":[{"role":"user","content":"`+long+`"}]}`))
	defer common.CleanupBodyStorage(c)
	w := MaybeStartContentLogCapture(c, types.RelayFormatOpenAI, 5, "sample", "default", "test", false)
	require.NotNil(t, w)
	_, err = w.WriteString(`{"choices":[{"message":{"content":"` + long + `"}}]}`)
	require.NoError(t, err)
	w.FinalizeAndEnqueue(c, ContentLogCaptureMeta{RequestID: "unlimited", UserID: 5}, true, "")
	require.NoError(t, FlushContentLogWriter(context.Background()))
	row, err := model.GetRequestContentLogByRequestID(context.Background(), "unlimited")
	require.NoError(t, err)
	require.False(t, row.RequestTruncated || row.ResponseTruncated)
	require.Contains(t, string(row.RequestContent), long)
	require.Contains(t, string(row.ResponseContent), long)
	require.Zero(t, contentLogQueuedBytes)
}

func TestContentLogQueuedBytesLimit(t *testing.T) {
	ResetContentLogWriterForTest()
	defer ResetContentLogWriterForTest()
	contentLogWriterMu.Lock()
	contentLogQueue = make(chan contentLogWriteTask, 5)
	contentLogWriterStarted = true
	contentLogQueuedBytes = contentLogQueueMaxBytes - 4
	contentLogWriterMu.Unlock()
	row := &model.RequestContentLog{RequestContent: "{}", ResponseContent: "{}"}
	require.True(t, enqueueRequestContentLog(row, 0))
	require.False(t, enqueueRequestContentLog(row, 0))
	require.EqualValues(t, 1, GetContentLogWriterStats().DroppedTotal)
}
