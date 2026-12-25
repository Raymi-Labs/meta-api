package controller

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const pulseDailyUsageMaxBodyBytes = 4 << 10

var pulseUsageNow = time.Now

type pulseDailyUsageRequest struct {
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
}

func PulseYesterdayUsage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id := c.GetUint64("pulse_service_user_id")
	if id == 0 || id > math.MaxInt {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 {
		c.AbortWithStatus(http.StatusBadRequest)
		return
	}
	if !common.LogConsumeEnabled {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "usage_logs_disabled"})
		return
	}
	date, total, err := model.PulseYesterdayUsage(c.Request.Context(), int(id), pulseUsageNow())
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "usage_unavailable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"date": date, "recorded_consume_quota": total, "completeness": "unknown"})
}

func PulseDailyUsage(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	id := c.GetUint64("pulse_service_user_id")
	if id == 0 || id > math.MaxInt {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	if c.Request.URL.RawQuery != "" || c.Request.Body == nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	raw, err := io.ReadAll(io.LimitReader(c.Request.Body, pulseDailyUsageMaxBodyBytes+1))
	if err != nil || len(raw) > pulseDailyUsageMaxBodyBytes {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	var req pulseDailyUsageRequest
	if err := common.DecodeJsonStrictDisallowUnknownFields(bytes.NewReader(raw), &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	now := pulseUsageNow()
	if _, _, _, err := model.ValidatePulseDailyUsageRange(req.StartDate, req.EndDate, now); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_date_range"})
		return
	}
	if !common.LogConsumeEnabled {
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "usage_logs_disabled"})
		return
	}
	report, err := model.PulseDailyUsage(c.Request.Context(), int(id), req.StartDate, req.EndDate, now)
	if err != nil {
		if errors.Is(err, model.ErrInvalidPulseRange) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_date_range"})
			return
		}
		logger.LogWarn(c, fmt.Sprintf("pulse daily usage unavailable for user %d (%s..%s): %v", id, req.StartDate, req.EndDate, err))
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "usage_unavailable"})
		return
	}
	c.JSON(http.StatusOK, report)
}
