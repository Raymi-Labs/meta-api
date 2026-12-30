package service

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

func TestContentLogSSEDataURI(t *testing.T) {
	body := strings.Repeat("YQAA", 1024)
	for _, chunks := range [][]string{
		{"data:image/png;base64," + body},
		{"data:image/png;base64,", body},
		{"d", "at", "a:im", "age/png;b", "ase64,", "YQAA", body},
		{"DATA:image/png;charset=utf-8;BASE", "64,YQ", "AA"},
	} {
		a := newContentStreamAccumulator(ContentLogProtocolOpenAIChat, ContentExtractOptions{MaxChars: 1024, IncludeReasoning: true})
		for _, delta := range append(chunks, " end") {
			frame := fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%[1]q,\"reasoning_content\":%[1]q,\"function_call\":{\"name\":\"example\",\"arguments\":%[1]q}}}]}\n\n", delta)
			a.FeedBytes([]byte(frame[:12]))
			a.FeedBytes([]byte(frame[12:]))
		}
		r, preview := a.Finish()
		require.Equal(t, "[image omitted] end", r.Text)
		require.Equal(t, r.Text, preview)
		require.Equal(t, r.Text, r.Reasoning)
		require.Len(t, r.ToolCalls, 1)
		require.Equal(t, r.Text, r.ToolCalls[0].Arguments)
		require.Equal(t, 3, r.MediaSummary["image"])
		require.False(t, r.Truncated)
		a.Reset()
		a.appendText("data:image/png;base64,YQAA")
		a.Reset()
		a.appendText("retry completed")
		r, preview = a.Finish()
		require.Equal(t, "retry completed", preview)
		require.Empty(t, r.MediaSummary)
	}
}

func TestContentLogReasoningPolicyPreservesUserText(t *testing.T) {
	opts := ContentExtractOptions{MaxChars: 1024}
	request, _, _ := ExtractRequestContent(ContentLogProtocolOpenAIChat, []byte("{\"messages\":[{\"role\":\"user\",\"content\":\"print <think>\"},{\"role\":\"assistant\",\"content\":\"<think>secret</think>reply\"}]}"), opts)
	require.Len(t, request.Messages, 2)
	require.Equal(t, "print <think>", request.Messages[0].Content)
	require.Equal(t, "reply", request.Messages[1].Content)
	a := newContentStreamAccumulator(ContentLogProtocolOpenAIChat, opts)
	a.appendText("<thi")
	a.appendText("nk>secret</th")
	a.appendText("ink>final<think>unfinished")
	r, preview := a.Finish()
	require.Equal(t, "final", r.Text)
	require.Equal(t, "final", preview)
}

func TestContentLogDropPreservesCap(t *testing.T) {
	before := common.RedisEnabled
	common.RedisEnabled = false
	defer func() { common.RedisEnabled = before }()
	defer operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{Enabled: true, SampleRate: 100, MaxRecordsPerUserPerDay: 1})()
	ResetContentLogWriterForTest()
	defer ResetContentLogWriterForTest()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"messages":[{"role":"user","content":"sample"}]}`))
	defer common.CleanupBodyStorage(c)
	w := MaybeStartContentLogCapture(c, types.RelayFormatOpenAI, 7, "sample", "default", "test", false)
	if w == nil {
		t.Fatal("not captured")
	}
	contentLogWriterMu.Lock()
	contentLogQueue = make(chan contentLogWriteTask, 1)
	contentLogQueue <- contentLogWriteTask{}
	contentLogWriterStarted = true
	contentLogWriterMu.Unlock()
	w.FinalizeAndEnqueue(c, ContentLogCaptureMeta{RequestID: "review", UserID: 7}, true, "")
	stats := GetContentLogWriterStats()
	available := canCaptureUserDailyContentLog(context.Background(), 7, 1)
	require.EqualValues(t, 0, stats.EnqueuedTotal)
	require.EqualValues(t, 1, stats.DroppedTotal)
	require.True(t, available)
}

func TestContentLogWriterClose(t *testing.T) {
	ResetContentLogWriterForTest()
	defer ResetContentLogWriterForTest()
	require.NoError(t, FlushContentLogWriter(context.Background()))
	require.False(t, enqueueRequestContentLog(&model.RequestContentLog{RequestId: "late"}, 0))
	for round := 0; round < 100; round++ {
		contentLogWriterMu.Lock()
		contentLogQueue = make(chan contentLogWriteTask, 32)
		contentLogWriterStarted = true
		contentLogWriterClosed = false
		contentLogWriterMu.Unlock()
		var wg sync.WaitGroup
		start := make(chan struct{})
		for j := 0; j < 17; j++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				if i == 8 {
					_ = FlushContentLogWriter(context.Background())
					return
				}
				enqueueRequestContentLog(&model.RequestContentLog{RequestId: "sample"}, 0)
			}(j)
		}
		close(start)
		wg.Wait()
	}
	stats := GetContentLogWriterStats()
	require.EqualValues(t, 1601, stats.DroppedTotal+stats.EnqueuedTotal)
}

func TestContentLogRedisCap(t *testing.T) {
	ResetContentLogWriterForTest()
	defer ResetContentLogWriterForTest()
	oldEnabled, oldClient := common.RedisEnabled, common.RDB
	defer func() { common.RedisEnabled, common.RDB = oldEnabled, oldClient }()
	db := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: db.Addr(), MaxRetries: -1})
	common.RedisEnabled, common.RDB = true, client
	ctx := context.Background()
	if !consumeRedisContentLogQuota(ctx, 10, 1, time.Now()) {
		t.Fatal("1st request should be allowed")
	}
	if canCaptureUserDailyContentLog(ctx, 10, 1) {
		t.Fatal("healthy Redis pre-check should reject next request")
	}
	require.False(t, consumeRedisContentLogQuota(ctx, 10, 1, time.Now()))
	key := contentLogDailyKey(10, time.Now())
	count, err := db.Get(key)
	require.NoError(t, err)
	require.Equal(t, "1", count)
	require.Positive(t, db.TTL(key))
	db.Close()
	defer client.Close()
	require.False(t, canCaptureUserDailyContentLog(ctx, 10, 1))
	require.False(t, consumeRedisContentLogQuota(ctx, 10, 1, time.Now()))
	require.True(t, canCaptureUserDailyContentLog(ctx, 10, 0))
}

func TestContentLogCommittedStreamFailure(t *testing.T) {
	defer operation_setting.SetContentLogSetting(operation_setting.ContentLogSetting{Enabled: true, SampleRate: 100})()
	ResetContentLogWriterForTest()
	defer ResetContentLogWriterForTest()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader("{}"))
	defer common.CleanupBodyStorage(c)
	w := MaybeStartContentLogCapture(c, types.RelayFormatOpenAI, 7, "sample", "default", "test", true)
	require.NotNil(t, w)
	w.Header().Set("Content-Type", "text/event-stream")
	_, err := w.WriteString("data: {}\n\n")
	require.NoError(t, err)
	w.WriteHeader(500) // the client has already received 200
	contentLogWriterMu.Lock()
	contentLogQueue = make(chan contentLogWriteTask, 1)
	contentLogWriterStarted = true
	contentLogWriterMu.Unlock()
	w.FinalizeAndEnqueue(c, ContentLogCaptureMeta{RequestID: "stream-error", UserID: 7}, false, "stream failed")
	require.Len(t, contentLogQueue, 1)
	task := <-contentLogQueue
	require.False(t, task.row.IsSuccess)
	require.Equal(t, 200, task.row.StatusCode)
}
