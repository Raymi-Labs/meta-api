package service

import (
	"bytes"
	"context"
	"fmt"
	"math/rand/v2"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const (
	contentLogQueueCapacity     = 1024
	contentLogQueueMaxBytes     = 128 << 20 // queued JSON, independent of the row count
	contentLogWorkerCount       = 2
	contentLogWriteTimeout      = 5 * time.Second
	contentLogMaxRawBodyBytes   = 8 << 20 // skip extracting absurdly large non-text bodies
	contentLogMaxCaptureRawBuf  = 2 << 20 // bounded raw buffer for non-SSE responses
	contentLogRetentionInterval = time.Hour
	contentLogRetentionBatch    = 1000
)

type ContentLogWriterStats struct {
	QueueLen      int   `json:"queue_len"`
	QueueCap      int   `json:"queue_cap"`
	EnqueuedTotal int64 `json:"enqueued_total"`
	WrittenTotal  int64 `json:"written_total"`
	DroppedTotal  int64 `json:"dropped_total"`
	FailedTotal   int64 `json:"failed_total"`
}

type contentLogWriteTask struct {
	row        *model.RequestContentLog
	redisLimit int
	queuedAt   time.Time
}

var (
	contentLogWriterMu      sync.Mutex
	contentLogQueue         chan contentLogWriteTask
	contentLogQueuedBytes   int
	contentLogWorkersWG     sync.WaitGroup
	contentLogWriterStarted bool
	contentLogWriterClosed  bool

	contentLogEnqueuedTotal atomic.Int64
	contentLogWrittenTotal  atomic.Int64
	contentLogDroppedTotal  atomic.Int64
	contentLogFailedTotal   atomic.Int64

	contentLogRetentionOnce    sync.Once
	contentLogRetentionRunning atomic.Bool

	contentLogDailyMemMu  sync.Mutex
	contentLogDailyMemDay string
	contentLogDailyMemCnt = make(map[int]int)
)

// ContentLogProtocolForRelay maps a relay format + path to one of the supported
// conversation protocols. Returns ("", false) for non-conversation endpoints
// (embeddings, images, audio, rerank, moderations, websockets).
func ContentLogProtocolForRelay(relayFormat types.RelayFormat, path string) (string, bool) {
	switch relayFormat {
	case types.RelayFormatClaude:
		if path == relayconstant.ClaudeCountTokensPath {
			return "", false
		}
		return ContentLogProtocolClaudeMessages, true
	case types.RelayFormatOpenAIResponses, types.RelayFormatOpenAIResponsesCompaction:
		return ContentLogProtocolOpenAIResponses, true
	case types.RelayFormatGemini:
		if strings.HasSuffix(path, ":embedContent") || strings.HasSuffix(path, ":batchEmbedContents") {
			return "", false
		}
		return ContentLogProtocolGemini, true
	case types.RelayFormatOpenAI:
		switch path {
		case "/v1/chat/completions", "/pg/chat/completions":
			return ContentLogProtocolOpenAIChat, true
		case "/v1/completions":
			return ContentLogProtocolOpenAICompletions, true
		default:
			return "", false
		}
	default:
		return "", false
	}
}

// ContentLogCaptureMeta carries request metadata needed for pre-filtering and
// persistence without coupling service -> relay packages.
type ContentLogCaptureMeta struct {
	RequestID         string
	UserID            int
	Username          string
	TokenID           int
	TokenName         string
	ChannelID         int
	GroupName         string
	ModelName         string
	UpstreamModelName string
	Protocol          string
	Endpoint          string
	IsStream          bool
	PromptTokens      int
	CompletionTokens  int
}

// ContentCaptureWriter passively observes response bytes written to the client.
// For SSE streams it parses frames incrementally into a bounded accumulator; for
// non-stream JSON responses it buffers up to contentLogMaxCaptureRawBuf bytes.
// It never modifies bytes written to the client and preserves FlushError/Unwrap.
type ContentCaptureWriter struct {
	gin.ResponseWriter
	setting  operation_setting.ContentLogSettingSnapshot
	protocol string
	isStream bool

	mu                  sync.Mutex
	streamMode          bool
	convertingReasoning bool
	acc                 *contentStreamAccumulator
	rawBuf              bytes.Buffer
	rawLimit            int
	rawTruncated        bool
	responseBytes       int
	contentEnc          string
}

var _ gin.ResponseWriter = (*ContentCaptureWriter)(nil)

// MaybeStartContentLogCapture checks whether the current relay request is
// eligible for content capture. Returns nil immediately when disabled or
// filtered out, incurring zero writer wrapping or memory overhead.
func MaybeStartContentLogCapture(c *gin.Context, relayFormat types.RelayFormat, userID int, username, group, modelName string, isStream bool) *ContentCaptureWriter {
	if c == nil || c.Writer == nil {
		return nil
	}
	snap := operation_setting.GetContentLogSetting()
	if !snap.Enabled {
		return nil
	}
	protocol, ok := ContentLogProtocolForRelay(relayFormat, c.Request.URL.Path)
	if !ok {
		return nil
	}
	if !snap.MatchesUser(userID, username) || !snap.MatchesModel(modelName) {
		return nil
	}
	// Auto group resolves to a concrete group during channel selection; defer
	// group filtering to FinalizeAndEnqueue when the initial group is "auto".
	if !strings.EqualFold(strings.TrimSpace(group), "auto") && !snap.MatchesGroup(group) {
		return nil
	}
	if snap.SampleRate < 100 && rand.IntN(100) >= snap.SampleRate {
		return nil
	}
	if snap.MaxRecordsPerUserPerDay > 0 && !canCaptureUserDailyContentLog(c.Request.Context(), userID, snap.MaxRecordsPerUserPerDay) {
		return nil
	}

	rawLimit := contentLogMaxCaptureRawBuf
	if snap.MaxResponseChars > 0 {
		rawLimit = min(rawLimit, max(snap.MaxResponseChars*8, 512<<10))
	}
	w := &ContentCaptureWriter{
		ResponseWriter: c.Writer,
		setting:        snap,
		protocol:       protocol,
		isStream:       isStream,
		rawLimit:       rawLimit,
		acc: newContentStreamAccumulator(protocol, ContentExtractOptions{
			MaxChars:            snap.MaxResponseChars,
			IncludeSystemPrompt: snap.IncludeSystemPrompt,
			IncludeReasoning:    snap.IncludeReasoning,
		}),
	}
	if !snap.IncludeReasoning && protocol == ContentLogProtocolOpenAIChat {
		c.Set(contentLogOriginalChatKey, w)
	}
	return w
}

const contentLogOriginalChatKey = "content_log_original_chat"

// CaptureOriginalChatDelta keeps the original field boundaries when the
// channel converts reasoning_content into ordinary text for the client.
// The scope includes any synthetic opening/closing frames for this delta.
func CaptureOriginalChatDelta(c *gin.Context, original string) func() {
	if c == nil {
		return nil
	}
	v, _ := c.Get(contentLogOriginalChatKey)
	w, ok := v.(*ContentCaptureWriter)
	if !ok {
		return nil
	}
	w.mu.Lock()
	before := w.responseBytes
	w.convertingReasoning = true
	w.mu.Unlock()
	return func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.convertingReasoning = false
		if w.streamMode && w.responseBytes > before {
			w.acc.processLine("data: " + original)
		}
	}
}

func (w *ContentCaptureWriter) BeginAttempt() {
	if w == nil {
		return
	}
	w.mu.Lock()
	w.streamMode = false
	w.acc.Reset()
	w.rawBuf.Reset()
	w.rawTruncated = false
	w.responseBytes = 0
	w.contentEnc = ""
	w.mu.Unlock()
}

func (w *ContentCaptureWriter) WriteHeader(code int) {
	w.mu.Lock()
	w.captureHeadersLocked()
	w.mu.Unlock()
	w.ResponseWriter.WriteHeader(code)
}

func (w *ContentCaptureWriter) WriteHeaderNow() {
	w.mu.Lock()
	w.captureHeadersLocked()
	w.mu.Unlock()
	w.ResponseWriter.WriteHeaderNow()
}

func (w *ContentCaptureWriter) Write(data []byte) (int, error) {
	n, err := w.ResponseWriter.Write(data)
	if n > 0 {
		w.observeBytes(data[:n])
	}
	return n, err
}

func (w *ContentCaptureWriter) WriteString(data string) (int, error) {
	n, err := w.ResponseWriter.WriteString(data)
	if n > 0 {
		w.observeBytes([]byte(data[:n]))
	}
	return n, err
}

func (w *ContentCaptureWriter) Flush() {
	_ = w.FlushError()
}

func (w *ContentCaptureWriter) FlushError() error {
	if flusher, ok := w.ResponseWriter.(interface{ FlushError() error }); ok {
		return flusher.FlushError()
	}
	w.ResponseWriter.Flush()
	return nil
}

func (w *ContentCaptureWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *ContentCaptureWriter) captureHeadersLocked() {
	h := w.ResponseWriter.Header()
	if h == nil {
		return
	}
	if ct := strings.ToLower(h.Get("Content-Type")); strings.Contains(ct, "text/event-stream") {
		w.streamMode = true
	}
	if enc := h.Get("Content-Encoding"); enc != "" {
		w.contentEnc = enc
	}
}

func (w *ContentCaptureWriter) observeBytes(chunk []byte) {
	defer func() {
		// Content capture must never disrupt live relay responses.
		_ = recover()
	}()
	w.mu.Lock()
	defer w.mu.Unlock()

	w.responseBytes += len(chunk)
	if !w.streamMode {
		w.captureHeadersLocked()
	}
	if w.streamMode {
		if w.convertingReasoning {
			return
		}
		w.acc.FeedBytes(chunk)
		return
	}
	remaining := w.rawLimit - w.rawBuf.Len()
	if remaining <= 0 {
		w.rawTruncated = true
		return
	}
	if len(chunk) > remaining {
		_, _ = w.rawBuf.Write(chunk[:remaining])
		w.rawTruncated = true
		return
	}
	_, _ = w.rawBuf.Write(chunk)
}

// FinalizeAndEnqueue extracts readable request and response content and queues
// an asynchronous write to CONTENT_LOG_DB. It returns immediately and never fails
// the caller's request.
func (w *ContentCaptureWriter) FinalizeAndEnqueue(c *gin.Context, meta ContentLogCaptureMeta, success bool, fallbackErrorMessage string) {
	if w == nil || c == nil {
		return
	}
	defer func() {
		_ = recover()
	}()

	if w.setting.RecordOnlySuccess && !success {
		return
	}
	if !w.setting.MatchesGroup(meta.GroupName) {
		return
	}
	if strings.TrimSpace(meta.RequestID) == "" {
		return
	}
	var reqBytes []byte
	var reqSizeBytes int
	if storage, err := common.GetBodyStorage(c); err == nil && storage != nil {
		reqSizeBytes = int(storage.Size())
		if storage.Size() > 0 && storage.Size() <= contentLogMaxRawBodyBytes {
			if raw, readErr := storage.Bytes(); readErr == nil {
				reqBytes = raw
			}
		}
	}

	reqOpts := ContentExtractOptions{
		MaxChars:            w.setting.MaxRequestChars,
		IncludeSystemPrompt: w.setting.IncludeSystemPrompt,
		IncludeReasoning:    w.setting.IncludeReasoning,
	}
	extractedReq, reqPreview, msgCount := ExtractRequestContent(w.protocol, reqBytes, reqOpts)
	if reqSizeBytes > contentLogMaxRawBodyBytes {
		extractedReq.Truncated = true
	}

	w.mu.Lock()
	statusCode := w.ResponseWriter.Status()
	streamMode := w.streamMode
	rawCopy := append([]byte(nil), w.rawBuf.Bytes()...)
	rawTruncated := w.rawTruncated
	respSizeBytes := w.responseBytes
	contentEnc := w.contentEnc
	var extractedResp ExtractedResponseContent
	var respPreview string
	if streamMode {
		extractedResp, respPreview = w.acc.Finish()
	}
	w.mu.Unlock()

	if !streamMode {
		respOpts := ContentExtractOptions{
			MaxChars:            w.setting.MaxResponseChars,
			IncludeSystemPrompt: w.setting.IncludeSystemPrompt,
			IncludeReasoning:    w.setting.IncludeReasoning,
		}
		extractedResp, respPreview = ExtractNonStreamResponseContent(w.protocol, rawCopy, contentEnc, respOpts)
		if rawTruncated {
			extractedResp.Truncated = true
		}
	}
	if !success && extractedResp.ErrorMessage == "" && strings.TrimSpace(fallbackErrorMessage) != "" {
		extractedResp.ErrorMessage = truncateRunesWithEllipsis(sanitizeInlineDataURIs(strings.TrimSpace(fallbackErrorMessage), nil), 2048)
		if respPreview == "" {
			respPreview = buildResponsePreview(extractedResp)
		}
	}

	reqJSONBytes, err := common.Marshal(extractedReq)
	if err != nil {
		reqJSONBytes = []byte("{}")
	}
	respJSONBytes, err := common.Marshal(extractedResp)
	if err != nil {
		respJSONBytes = []byte("{}")
	}

	row := &model.RequestContentLog{
		RequestId:         meta.RequestID,
		UserId:            meta.UserID,
		Username:          meta.Username,
		TokenId:           meta.TokenID,
		TokenName:         meta.TokenName,
		ChannelId:         meta.ChannelID,
		GroupName:         meta.GroupName,
		ModelName:         meta.ModelName,
		UpstreamModelName: meta.UpstreamModelName,
		Protocol:          w.protocol,
		Endpoint:          meta.Endpoint,
		IsStream:          meta.IsStream || streamMode,
		StatusCode:        statusCode,
		IsSuccess:         success,
		PromptTokens:      meta.PromptTokens,
		CompletionTokens:  meta.CompletionTokens,
		MessageCount:      msgCount,
		RequestPreview:    reqPreview,
		ResponsePreview:   respPreview,
		RequestContent:    model.ContentLogJSON(reqJSONBytes),
		ResponseContent:   model.ContentLogJSON(respJSONBytes),
		RequestTruncated:  extractedReq.Truncated,
		ResponseTruncated: extractedResp.Truncated,
		RequestSizeBytes:  reqSizeBytes,
		ResponseSizeBytes: respSizeBytes,
		CreatedAt:         common.GetTimestamp(),
	}

	enqueueRequestContentLog(row, w.setting.MaxRecordsPerUserPerDay)
}

// The caller holds contentLogWriterMu until after sending to the queue.
func contentLogQueueLocked() chan contentLogWriteTask {
	if contentLogWriterClosed {
		return nil
	}
	if !contentLogWriterStarted {
		contentLogQueue = make(chan contentLogWriteTask, contentLogQueueCapacity)
		contentLogWriterStarted = true
		for i := 0; i < contentLogWorkerCount; i++ {
			contentLogWorkersWG.Add(1)
			go runContentLogWorker(contentLogQueue)
		}
	}
	return contentLogQueue
}

func runContentLogWorker(ch <-chan contentLogWriteTask) {
	defer contentLogWorkersWG.Done()
	for task := range ch {
		if task.row == nil {
			continue
		}
		contentLogWriterMu.Lock()
		contentLogQueuedBytes -= len(task.row.RequestContent) + len(task.row.ResponseContent)
		contentLogWriterMu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), contentLogWriteTimeout)
		if task.redisLimit > 0 && !consumeRedisContentLogQuota(ctx, task.row.UserId, task.redisLimit, task.queuedAt) {
			cancel()
			contentLogDroppedTotal.Add(1)
			continue
		}
		err := model.CreateRequestContentLog(ctx, task.row)
		cancel()
		if err != nil {
			contentLogFailedTotal.Add(1)
			common.SysError("failed to persist request content log")
			continue
		}
		contentLogWrittenTotal.Add(1)
	}
}

// Check capacity and send while holding the same lock as shutdown. Workers
// can only free slots. Never perform network I/O in this critical section.
func enqueueRequestContentLog(row *model.RequestContentLog, limit int) bool {
	if row == nil {
		return false
	}
	contentLogWriterMu.Lock()
	defer contentLogWriterMu.Unlock()
	ch := contentLogQueueLocked()
	size := len(row.RequestContent) + len(row.ResponseContent)
	if ch == nil || len(ch) == cap(ch) || size > contentLogQueueMaxBytes-contentLogQueuedBytes {
		contentLogDroppedTotal.Add(1)
		return false
	}
	task := contentLogWriteTask{row: row}
	if limit > 0 && row.UserId > 0 {
		if common.RedisEnabled {
			task.redisLimit, task.queuedAt = limit, time.Now()
		} else if !checkMemoryContentLogQuota(row.UserId, limit, true) {
			contentLogDroppedTotal.Add(1)
			return false
		}
	}
	contentLogQueuedBytes += size
	ch <- task
	contentLogEnqueuedTotal.Add(1)
	return true
}

// FlushContentLogWriter also seals a writer that hasn't received its first row.
func FlushContentLogWriter(ctx context.Context) error {
	contentLogWriterMu.Lock()
	if !contentLogWriterClosed {
		contentLogWriterClosed = true
		if contentLogWriterStarted {
			close(contentLogQueue)
		}
	}
	contentLogWriterMu.Unlock()

	done := make(chan struct{})
	go func() {
		contentLogWorkersWG.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// ResetContentLogWriterForTest resets queue/counters for isolated tests.
func ResetContentLogWriterForTest() {
	_ = FlushContentLogWriter(context.Background())
	contentLogWriterMu.Lock()
	contentLogQueue = nil
	contentLogQueuedBytes = 0
	contentLogWriterStarted = false
	contentLogWriterClosed = false
	contentLogWriterMu.Unlock()

	contentLogEnqueuedTotal.Store(0)
	contentLogWrittenTotal.Store(0)
	contentLogDroppedTotal.Store(0)
	contentLogFailedTotal.Store(0)

	contentLogDailyMemMu.Lock()
	contentLogDailyMemDay = ""
	contentLogDailyMemCnt = make(map[int]int)
	contentLogDailyMemMu.Unlock()
}

func GetContentLogWriterStats() ContentLogWriterStats {
	contentLogWriterMu.Lock()
	qLen := len(contentLogQueue)
	qCap := cap(contentLogQueue)
	if qCap == 0 {
		qCap = contentLogQueueCapacity
	}
	contentLogWriterMu.Unlock()

	return ContentLogWriterStats{
		QueueLen:      qLen,
		QueueCap:      qCap,
		EnqueuedTotal: contentLogEnqueuedTotal.Load(),
		WrittenTotal:  contentLogWrittenTotal.Load(),
		DroppedTotal:  contentLogDroppedTotal.Load(),
		FailedTotal:   contentLogFailedTotal.Load(),
	}
}

func contentLogDailyKey(userID int, now time.Time) string {
	return fmt.Sprintf("content_log:daily:v1:%s:%d", now.UTC().Format("20060102"), userID)
}

func canCaptureUserDailyContentLog(ctx context.Context, userID, limit int) bool {
	if limit <= 0 || userID <= 0 {
		return true
	}
	if !common.RedisEnabled {
		return checkMemoryContentLogQuota(userID, limit, false)
	}
	if common.RDB == nil {
		return false
	}
	checkCtx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	count, err := common.RDB.Get(checkCtx, contentLogDailyKey(userID, time.Now())).Int()
	return err == redis.Nil || (err == nil && count >= 0 && count < limit)
}

// Commit the UTC admission day atomically across workers/nodes. An unavailable
// Redis cannot safely be substituted with a fresh per-process counter.
var contentLogQuotaScript = redis.NewScript(`
local used = tonumber(redis.call('GET', KEYS[1]) or '0')
if not used or used < 0 or used >= tonumber(ARGV[1]) then return 0 end
redis.call('INCR', KEYS[1])
redis.call('EXPIRE', KEYS[1], 90000)
return 1
`)

func consumeRedisContentLogQuota(ctx context.Context, userID, limit int, queuedAt time.Time) bool {
	if common.RDB == nil {
		return false
	}
	checkCtx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
	defer cancel()
	allowed, err := contentLogQuotaScript.Run(checkCtx, common.RDB, []string{contentLogDailyKey(userID, queuedAt)}, limit).Int()
	return err == nil && allowed == 1
}

func checkMemoryContentLogQuota(userID, limit int, consume bool) bool {
	contentLogDailyMemMu.Lock()
	defer contentLogDailyMemMu.Unlock()
	day := time.Now().UTC().Format("20060102")
	if day != contentLogDailyMemDay {
		contentLogDailyMemDay = day
		contentLogDailyMemCnt = make(map[int]int)
	}
	if contentLogDailyMemCnt[userID] >= limit {
		return false
	}
	if consume {
		contentLogDailyMemCnt[userID]++
	}
	return true
}

// StartContentLogRetentionTask starts the master-node periodic TTL cleanup for
// request_content_logs governed by content_log_setting.retention_days.
func StartContentLogRetentionTask() {
	contentLogRetentionOnce.Do(func() {
		if !common.IsMasterNode {
			return
		}
		gopool.Go(func() {
			for {
				timer := time.NewTimer(contentLogRetentionInterval)
				<-timer.C
				timer.Stop()
				runContentLogRetentionOnce()
			}
		})
	})
}

func runContentLogRetentionOnce() {
	days := operation_setting.GetContentLogSetting().RetentionDays
	if days <= 0 {
		return
	}
	if !contentLogRetentionRunning.CompareAndSwap(false, true) {
		return
	}
	defer contentLogRetentionRunning.Store(false)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cutoff := time.Now().AddDate(0, 0, -days).Unix()
	deleted, err := model.DeleteOldRequestContentLogs(ctx, cutoff, contentLogRetentionBatch)
	if err != nil {
		logger.LogError(ctx, "content log retention failed: "+err.Error())
		return
	}
	if deleted > 0 {
		logger.LogInfo(ctx, fmt.Sprintf("content log retention removed %d rows older than %d days", deleted, days))
	}
}
