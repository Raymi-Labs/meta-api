package controller

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const (
	contentLogExportDefaultLimit = 5000
	contentLogExportMaxLimit     = 50000
	contentLogExportMaxBytes     = 128 << 20
	contentLogExportTimeout      = 60 * time.Second
)

type requestContentLogDetailResponse struct {
	Id                int64           `json:"id"`
	RequestId         string          `json:"request_id"`
	UserId            int             `json:"user_id"`
	Username          string          `json:"username"`
	TokenId           int             `json:"token_id"`
	TokenName         string          `json:"token_name"`
	ChannelId         int             `json:"channel_id"`
	GroupName         string          `json:"group_name"`
	ModelName         string          `json:"model_name"`
	UpstreamModelName string          `json:"upstream_model_name"`
	Protocol          string          `json:"protocol"`
	Endpoint          string          `json:"endpoint"`
	IsStream          bool            `json:"is_stream"`
	StatusCode        int             `json:"status_code"`
	IsSuccess         bool            `json:"is_success"`
	PromptTokens      int             `json:"prompt_tokens"`
	CompletionTokens  int             `json:"completion_tokens"`
	MessageCount      int             `json:"message_count"`
	RequestPreview    string          `json:"request_preview"`
	ResponsePreview   string          `json:"response_preview"`
	Request           json.RawMessage `json:"request"`
	Response          json.RawMessage `json:"response"`
	RequestTruncated  bool            `json:"request_truncated"`
	ResponseTruncated bool            `json:"response_truncated"`
	RequestSizeBytes  int             `json:"request_size_bytes"`
	ResponseSizeBytes int             `json:"response_size_bytes"`
	CreatedAt         int64           `json:"created_at"`
	CreatedAtUTC      string          `json:"created_at_utc"`
}

func safeRawJSON(raw model.ContentLogJSON) json.RawMessage {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || !common.Valid([]byte(trimmed)) {
		return json.RawMessage("{}")
	}
	return json.RawMessage(trimmed)
}

func toRequestContentLogDetail(row *model.RequestContentLog) requestContentLogDetailResponse {
	return requestContentLogDetailResponse{
		Id:                row.Id,
		RequestId:         row.RequestId,
		UserId:            row.UserId,
		Username:          row.Username,
		TokenId:           row.TokenId,
		TokenName:         row.TokenName,
		ChannelId:         row.ChannelId,
		GroupName:         row.GroupName,
		ModelName:         row.ModelName,
		UpstreamModelName: row.UpstreamModelName,
		Protocol:          row.Protocol,
		Endpoint:          row.Endpoint,
		IsStream:          row.IsStream,
		StatusCode:        row.StatusCode,
		IsSuccess:         row.IsSuccess,
		PromptTokens:      row.PromptTokens,
		CompletionTokens:  row.CompletionTokens,
		MessageCount:      row.MessageCount,
		RequestPreview:    row.RequestPreview,
		ResponsePreview:   row.ResponsePreview,
		Request:           safeRawJSON(row.RequestContent),
		Response:          safeRawJSON(row.ResponseContent),
		RequestTruncated:  row.RequestTruncated,
		ResponseTruncated: row.ResponseTruncated,
		RequestSizeBytes:  row.RequestSizeBytes,
		ResponseSizeBytes: row.ResponseSizeBytes,
		CreatedAt:         row.CreatedAt,
		CreatedAtUTC:      time.Unix(row.CreatedAt, 0).UTC().Format(time.RFC3339),
	}
}

func GetContentLogStatus(c *gin.Context) {
	if c.Query("reconnect") == "1" {
		model.ForceReconnectContentLogDB(c.Request.Context())
	}
	dbStatus := model.GetContentLogDBStatus(c.Request.Context())
	writerStats := service.GetContentLogWriterStats()
	snap := operation_setting.GetContentLogSetting()
	common.ApiSuccess(c, gin.H{
		"db":      dbStatus,
		"writer":  writerStats,
		"setting": snap.ContentLogSetting,
	})
}

func GetRequestContentLog(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	requestID := strings.TrimSpace(c.Param("request_id"))
	if requestID == "" || len(requestID) > 64 {
		common.ApiErrorMsg(c, "无效的请求 ID")
		return
	}
	row, err := model.GetRequestContentLogByRequestID(c.Request.Context(), requestID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			common.ApiErrorMsg(c, "未找到该请求的内容记录")
			return
		}
		common.ApiErrorMsg(c, "查询请求内容失败，请检查内容日志库状态")
		return
	}
	common.ApiSuccess(c, toRequestContentLogDetail(row))
}

func DeleteHistoryContentLogs(c *gin.Context) {
	targetTimestamp, err := strconv.ParseInt(strings.TrimSpace(c.Query("target_timestamp")), 10, 64)
	if err != nil || targetTimestamp <= 0 {
		common.ApiErrorMsg(c, "target timestamp is required")
		return
	}
	count, err := model.DeleteOldRequestContentLogs(c.Request.Context(), targetTimestamp, 1000)
	if err != nil {
		common.ApiErrorMsg(c, "清理历史内容日志失败，请检查内容日志库状态")
		return
	}
	model.RecordLogWithAdminInfo(c.GetInt("id"), model.LogTypeManage,
		fmt.Sprintf("管理员清理历史请求内容日志（早于 %s，共删除 %d 条）", time.Unix(targetTimestamp, 0).UTC().Format(time.RFC3339), count),
		map[string]interface{}{
			"admin_id":         c.GetInt("id"),
			"admin_username":   c.GetString("username"),
			"target_timestamp": targetTimestamp,
			"deleted_count":    count,
		},
	)
	common.ApiSuccess(c, count)
}

func ExportRequestContentLogs(c *gin.Context) {
	fail := func(status int, message string) { c.JSON(status, gin.H{"success": false, "message": message}) }
	userID := c.GetInt("id")
	if userID <= 0 {
		fail(http.StatusUnauthorized, "请先登录")
		return
	}
	_, _, ok := csvExportRange(c)
	if !ok {
		return
	}
	logType, err := strconv.Atoi(c.DefaultQuery("type", "0"))
	if err != nil || logType < model.LogTypeUnknown || logType > model.LogTypeRefund {
		fail(http.StatusBadRequest, "日志类型无效")
		return
	}
	if raw := c.Query("channel"); raw != "" {
		channel, err := strconv.Atoi(raw)
		if err != nil || channel < 0 {
			fail(http.StatusBadRequest, "渠道 ID 无效")
			return
		}
	}
	filters, err := readUsageLogFilters(c, true)
	if err != nil {
		fail(http.StatusBadRequest, err.Error())
		return
	}

	limit := contentLogExportDefaultLimit
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		parsed, err := strconv.Atoi(rawLimit)
		if err != nil || parsed <= 0 || parsed > contentLogExportMaxLimit {
			fail(http.StatusBadRequest, fmt.Sprintf("导出条数上限必须是 1 到 %d 之间的整数", contentLogExportMaxLimit))
			return
		}
		limit = parsed
	}

	protocol := strings.TrimSpace(c.Query("protocol"))
	if protocol != "" {
		switch protocol {
		case service.ContentLogProtocolOpenAIChat,
			service.ContentLogProtocolOpenAICompletions,
			service.ContentLogProtocolClaudeMessages,
			service.ContentLogProtocolOpenAIResponses,
			service.ContentLogProtocolGemini:
		default:
			fail(http.StatusBadRequest, "不支持的协议类型筛选")
			return
		}
	}

	var onlySuccess *bool
	if rawSuccess := strings.TrimSpace(c.Query("only_success")); rawSuccess != "" {
		parsed, err := strconv.ParseBool(rawSuccess)
		if err != nil {
			fail(http.StatusBadRequest, "only_success 参数必须是布尔值")
			return
		}
		onlySuccess = &parsed
	}

	contentFilter := model.RequestContentLogFilter{
		AdminLogQueryFilters: filters,
		Protocol:             protocol,
		OnlySuccess:          onlySuccess,
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), contentLogExportTimeout)
	defer cancel()
	release, acquired, err := service.AcquireLogExportLock(ctx, userID)
	if err != nil {
		fail(http.StatusServiceUnavailable, "暂时无法导出，请稍后重试")
		return
	}
	if !acquired {
		fail(http.StatusTooManyRequests, "日志正在导出，请稍后重试")
		return
	}
	defer release()

	file, err := os.CreateTemp("", "newapi-content-log-export-*.jsonl")
	if err != nil {
		fail(http.StatusInternalServerError, "暂时无法导出，请稍后重试")
		return
	}
	defer os.Remove(file.Name())
	defer file.Close()

	writer := bufio.NewWriterSize(file, 64*1024)
	var writtenBytes int64
	err = model.WalkRequestContentLogs(ctx, contentFilter, limit, func(row *model.RequestContentLog) error {
		payload := toRequestContentLogDetail(row)
		line, marshalErr := common.Marshal(payload)
		if marshalErr != nil {
			return marshalErr
		}
		line = append(line, '\n')
		writtenBytes += int64(len(line))
		if writtenBytes > contentLogExportMaxBytes {
			return errors.New("导出文件超过 128 MB，请缩小筛选范围")
		}
		if _, writeErr := writer.Write(line); writeErr != nil {
			return writeErr
		}
		return nil
	})
	if err == nil {
		err = writer.Flush()
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		message := "导出失败，请缩小筛选范围后重试"
		if strings.HasPrefix(err.Error(), "导出超过") || strings.HasPrefix(err.Error(), "导出文件超过") {
			message = err.Error()
		}
		fail(http.StatusBadRequest, message)
		return
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		fail(http.StatusInternalServerError, "导出失败，请重试")
		return
	}
	info, err := file.Stat()
	if err != nil {
		fail(http.StatusInternalServerError, "导出失败，请重试")
		return
	}
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
	c.DataFromReader(http.StatusOK, info.Size(), "application/x-ndjson; charset=utf-8", file, map[string]string{
		"Content-Disposition": `attachment; filename="request-content-logs.jsonl"`,
	})
}
