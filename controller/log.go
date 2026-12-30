package controller

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func GetAllLogs(c *gin.Context)  { listUsageLogs(c, true) }
func GetUserLogs(c *gin.Context) { listUsageLogs(c, false) }

func listUsageLogs(c *gin.Context, admin bool) {
	f, err := readUsageLogFilters(c, admin)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	page := common.GetPageQuery(c)
	var logs []*model.Log
	var total int64
	if admin {
		logs, total, err = model.GetAllLogsFiltered(c.Request.Context(), f, page.GetStartIdx(), page.GetPageSize())
	} else {
		logs, total, err = model.GetUserLogsFilteredContext(c.Request.Context(), c.GetInt("id"), f, page.GetStartIdx(), page.GetPageSize())
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if admin && len(logs) > 0 && contextHasAdminPermission(c, constant.PermLogContentRead) {
		requestIDs := make([]string, 0, len(logs))
		for _, item := range logs {
			if item != nil && item.RequestId != "" {
				requestIDs = append(requestIDs, item.RequestId)
			}
		}
		if len(requestIDs) > 0 {
			lookupCtx, cancel := context.WithTimeout(c.Request.Context(), time.Second)
			existing, lookupErr := model.FindExistingContentLogRequestIDs(lookupCtx, requestIDs)
			cancel()
			if lookupErr == nil && len(existing) > 0 {
				for _, item := range logs {
					if item != nil && existing[item.RequestId] {
						item.HasContent = true
					}
				}
			}
		}
	}
	page.SetTotal(int(total))
	page.SetItems(logs)
	common.ApiSuccess(c, struct {
		*common.PageInfo
		ModelMatch string `json:"model_keyword_match,omitempty"`
		UserMatch  string `json:"user_match,omitempty"`
	}{page, f.ModelMatch.Kind(), f.UserMatch()})
}

// SearchAllLogs 保留兼容入口，当前仅返回接口已废弃提示。
func SearchAllLogs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": "该接口已废弃",
	})
}

// SearchUserLogs 保留兼容入口，当前仅返回接口已废弃提示。
func SearchUserLogs(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"success": false,
		"message": "该接口已废弃",
	})
}

func GetLogByKey(c *gin.Context) {
	tokenId := c.GetInt("token_id")
	if tokenId == 0 {
		c.JSON(200, gin.H{
			"success": false,
			"message": "无效的令牌",
		})
		return
	}
	logs, err := model.GetLogByTokenId(tokenId)
	if err != nil {
		c.JSON(200, gin.H{
			"success": false,
			"message": err.Error(),
		})
		return
	}
	c.JSON(200, gin.H{
		"success": true,
		"message": "",
		"data":    logs,
	})
}

func GetLogsStat(c *gin.Context)     { getUsageLogStat(c, true) }
func GetLogsSelfStat(c *gin.Context) { getUsageLogStat(c, false) }

func getUsageLogStat(c *gin.Context, admin bool) {
	f, err := readUsageLogFilters(c, admin)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	selfID := 0
	if !admin {
		selfID = c.GetInt("id")
	}
	stat, err := model.GetFilteredLogStat(c.Request.Context(), f, selfID)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, stat)
}

func GetTopUsers(c *gin.Context) {
	filters, err := readUsageLogFilters(c, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	filters.LogType = model.LogTypeConsume
	viewMode := c.DefaultQuery("view_mode", "both")
	quotaOrder := c.DefaultQuery("quota_order", "desc")
	requestOrder := c.DefaultQuery("request_order", "desc")
	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "10"))

	byQuota, byRequests, err := model.GetTopUsers(filters, limit, quotaOrder, requestOrder)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	common.ApiSuccess(c, gin.H{
		"by_quota":      byQuota,
		"by_requests":   byRequests,
		"view_mode":     viewMode,
		"quota_order":   quotaOrder,
		"request_order": requestOrder,
		"limit":         limit,
	})
}

func DeleteHistoryLogs(c *gin.Context) {
	targetTimestamp, _ := strconv.ParseInt(c.Query("target_timestamp"), 10, 64)
	if targetTimestamp == 0 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "target timestamp is required",
		})
		return
	}
	// 每批删除的行数取自与自动清理任务相同的配置，避免手动清理以远小于
	// 后台任务的批次反复往返日志库。
	count, err := model.DeleteOldLog(c.Request.Context(), targetTimestamp, service.LogRetentionBatchSize())
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    count,
	})
	return
}
