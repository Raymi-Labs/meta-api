package helper

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

func FlushWriter(c *gin.Context) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("flush panic recovered: %v", r)
		}
	}()

	if c == nil || c.Writer == nil {
		return nil
	}

	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}

	if err := flushStreamWriter(c.Writer); err != nil {
		return err
	}
	// Gin may hide a bottom-level flush error. If that flush canceled the
	// request, do not claim delivery merely because its wrapper returned nil.
	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done after flush: %w", c.Request.Context().Err())
	}
	return nil
}

func SetEventStreamHeaders(c *gin.Context) {
	// 检查是否已经设置过头部
	if _, exists := c.Get("event_stream_headers_set"); exists {
		return
	}

	// 设置标志，表示头部已经设置过
	c.Set("event_stream_headers_set", true)

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	c.Writer.Header().Set("Transfer-Encoding", "chunked")
	c.Writer.Header().Set("X-Accel-Buffering", "no")
	c.Writer = &streamResponseWriter{ResponseWriter: c.Writer}
}

func ClaudeData(c *gin.Context, resp dto.ClaudeResponse) (result error) {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}
	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}
	jsonData, err := common.Marshal(resp)
	if err != nil {
		return fmt.Errorf("error marshalling stream response: %w", err)
	}
	defer func() { observeDeliveredStreamFrame(c, string(jsonData), false, result) }()
	if _, err := c.Writer.Write([]byte(fmt.Sprintf("event: %s\ndata: %s\n\n", resp.Type, jsonData))); err != nil {
		return fmt.Errorf("write Messages event: %w", err)
	}
	return FlushWriter(c)
}

func ClaudeChunkData(c *gin.Context, resp dto.ClaudeResponse, data string) (result error) {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}
	defer func() { observeDeliveredStreamFrame(c, data, false, result) }()
	if c.Request != nil && c.Request.Context().Err() != nil {
		return c.Request.Context().Err()
	}
	// Keep the original signed/unknown fields and CustomEvent CR escaping.
	// One write per frame also installs the downstream write deadline only once.
	(common.CustomEvent{}).WriteContentType(c.Writer)
	payload := []byte("event: " + strings.ReplaceAll(resp.Type, "\r", `\r`) + "\ndata: " + strings.ReplaceAll(data, "\r", `\r`) + "\n\n")
	if n, err := c.Writer.Write(payload); err != nil {
		return err
	} else if n != len(payload) {
		return io.ErrShortWrite
	}
	return FlushWriter(c)
}

func ResponseChunkData(c *gin.Context, resp dto.ResponsesStreamResponse, data string) (result error) {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}
	defer func() { observeDeliveredStreamFrame(c, data, false, result) }()
	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}
	if err := (common.CustomEvent{Data: fmt.Sprintf("event: %s\n", resp.Type)}).Render(c.Writer); err != nil {
		return err
	}
	if err := (common.CustomEvent{Data: fmt.Sprintf("data: %s", data)}).Render(c.Writer); err != nil {
		return err
	}
	return FlushWriter(c)
}

func StringData(c *gin.Context, str string) (result error) {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}

	defer func() { observeDeliveredStreamFrame(c, str, false, result) }()
	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}

	if err := (common.CustomEvent{Data: "data: " + str}).Render(c.Writer); err != nil {
		return err
	}
	return FlushWriter(c)
}

func PingData(c *gin.Context) (result error) {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}

	defer func() { observeDeliveredStreamFrame(c, "", true, result) }()
	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}

	const payload = ": PING\n\n"
	if n, err := c.Writer.Write([]byte(payload)); err != nil {
		return fmt.Errorf("write ping data failed: %w", err)
	} else if n != len(payload) {
		return fmt.Errorf("write ping data failed: %w", io.ErrShortWrite)
	}
	return FlushWriter(c)
}

// ClaudePingData 按 Claude Messages SSE 协议下发 ping 事件。
// 相比 PingData 的注释行（": PING\n\n"），标准 ping 事件能被
// 部分对注释行不友好的中间代理/CDN 当作真正的数据帧，对长 reasoning
// 阶段保活更可靠。
func ClaudePingData(c *gin.Context) (result error) {
	if c == nil || c.Writer == nil {
		return errors.New("context or writer is nil")
	}

	defer func() { observeDeliveredStreamFrame(c, "", true, result) }()
	if c.Request != nil && c.Request.Context().Err() != nil {
		return fmt.Errorf("request context done: %w", c.Request.Context().Err())
	}

	const payload = "event: ping\ndata: {\"type\":\"ping\"}\n\n"
	if n, err := c.Writer.Write([]byte(payload)); err != nil {
		return fmt.Errorf("write claude ping data failed: %w", err)
	} else if n != len(payload) {
		return fmt.Errorf("write claude ping data failed: %w", io.ErrShortWrite)
	}
	return FlushWriter(c)
}

func ObjectData(c *gin.Context, object interface{}) error {
	if object == nil {
		return errors.New("object is nil")
	}
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	return StringData(c, string(jsonData))
}

func Done(c *gin.Context) {
	_ = StringData(c, "[DONE]")
}

func WssString(c *gin.Context, ws *websocket.Conn, str string) error {
	if ws == nil {
		logger.LogError(c, "websocket connection is nil")
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", str))
	return ws.WriteMessage(1, []byte(str))
}

func WssObject(c *gin.Context, ws *websocket.Conn, object interface{}) error {
	jsonData, err := common.Marshal(object)
	if err != nil {
		return fmt.Errorf("error marshalling object: %w", err)
	}
	if ws == nil {
		logger.LogError(c, "websocket connection is nil")
		return errors.New("websocket connection is nil")
	}
	//common.LogInfo(c, fmt.Sprintf("sending message: %s", jsonData))
	return ws.WriteMessage(1, jsonData)
}

func WssError(c *gin.Context, ws *websocket.Conn, openaiError types.OpenAIError) {
	if ws == nil {
		return
	}
	errorObj := &dto.RealtimeEvent{
		Type:    "error",
		EventId: GetLocalRealtimeID(c),
		Error:   &openaiError,
	}
	_ = WssObject(c, ws, errorObj)
}

func GetResponseID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("chatcmpl-%s", logID)
}

func GetLocalRealtimeID(c *gin.Context) string {
	logID := c.GetString(common.RequestIdKey)
	return fmt.Sprintf("evt_%s", logID)
}

func GenerateStartEmptyResponse(id string, createAt int64, model string, systemFingerprint *string) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: systemFingerprint,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				Delta: dto.ChatCompletionsStreamResponseChoiceDelta{
					Role:    "assistant",
					Content: common.GetPointer(""),
				},
			},
		},
	}
}

func GenerateStopResponse(id string, createAt int64, model string, finishReason string) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices: []dto.ChatCompletionsStreamResponseChoice{
			{
				FinishReason: &finishReason,
			},
		},
	}
}

func GenerateFinalUsageResponse(id string, createAt int64, model string, usage dto.Usage) *dto.ChatCompletionsStreamResponse {
	return &dto.ChatCompletionsStreamResponse{
		Id:                id,
		Object:            "chat.completion.chunk",
		Created:           createAt,
		Model:             model,
		SystemFingerprint: nil,
		Choices:           make([]dto.ChatCompletionsStreamResponseChoice, 0),
		Usage:             &usage,
	}
}
