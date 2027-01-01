package controller

import (
	"context"
	"net/http"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func publicOfficialPriceGaps() map[string]bool {
	items := visibleCatalogPricing(model.GetPricing(), common.RoleGuestUser, service.GetUserUsableGroups(""))
	gaps := make(map[string]bool)
	// Only project price data. The catalog also contains large, unrelated FAQ translations.
	for _, item := range items {
		if len(model.PublicOfficialPricing(item.ModelName, item.OfficialPricing).Tiers) == 0 {
			gaps[item.ModelName] = true
		}
	}
	return gaps
}

func FillOfficialPrices(c *gin.Context) {
	var payload struct {
		Models []struct {
			ID   int    `json:"id"`
			Name string `json:"model_name"`
		} `json:"models"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 65536)
	if c.ShouldBindJSON(&payload) != nil || len(payload.Models) < 1 || len(payload.Models) > 100 {
		common.ApiErrorMsg(c, "请选择 1 至 100 个模型")
		return
	}
	selected := map[int]string{}
	for _, item := range payload.Models {
		if item.ID <= 0 || item.Name == "" || selected[item.ID] != "" {
			common.ApiErrorMsg(c, "模型选择无效")
			return
		}
		selected[item.ID] = item.Name
	}
	if !modelCapabilitySyncMutex.TryLock() {
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": errModelCapabilityBusy.Error()})
		return
	}
	defer modelCapabilitySyncMutex.Unlock()
	ctx := c.Request.Context()
	gaps := publicOfficialPriceGaps()
	for id, name := range selected {
		if !gaps[name] {
			delete(selected, id)
		}
	}
	batch, err := model.PrepareOfficialPriceBackfill(ctx, selected)
	if err != nil {
		common.ApiErrorMsg(c, "无法读取模型资料")
		return
	}
	names := batch.Names()
	updated := 0
	if len(names) > 0 {
		fetchCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		entries, _, err := fetchManufacturerMetadata(fetchCtx, names, false)
		if err != nil {
			common.ApiErrorMsg(c, "官方参考价同步失败")
			return
		}
		updated, err = batch.Apply(ctx, entries)
		if updated > 0 {
			model.RefreshPricing()
		}
		if err != nil {
			common.ApiErrorMsg(c, "部分官方参考价未能保存，请刷新后重试")
			return
		}
	}
	common.ApiSuccess(c, gin.H{"updated": updated, "pending": len(names) - updated, "skipped": len(payload.Models) - len(names)})
}
