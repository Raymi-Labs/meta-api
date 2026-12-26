package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func retirementUnavailable(c *gin.Context) {
	common.ApiErrorMsg(c, "无法读取下架记录，请稍后重试")
}

func PendingRetirements(c *gin.Context) {
	var n int64
	if model.DB.WithContext(c.Request.Context()).Model(&model.ModelRetirement{}).Where("review = ?", model.RetirementPending).Count(&n).Error != nil {
		retirementUnavailable(c)
		return
	}
	common.ApiSuccess(c, n)
}

func ListRetirements(c *gin.Context) {
	db := model.DB.WithContext(c.Request.Context())
	var rows []model.ModelRetirement
	var checks []model.RetirementSourceCheck
	if db.Order("updated_at DESC, id DESC").Find(&rows).Error != nil || db.Order("source").Find(&checks).Error != nil {
		retirementUnavailable(c)
		return
	}
	now := time.Now().Unix()
	type listedRetirement struct {
		model.ModelRetirement
		Status string `json:"status"`
	}
	items := make([]listedRetirement, len(rows))
	for i, r := range rows {
		items[i] = listedRetirement{r, r.Status(now)}
	}
	common.ApiSuccess(c, gin.H{"items": items, "checks": checks, "now": now, "selection_limit": model.MaxRetirementSelection})
}

// Adding evidence never enables a deny rule. The source URL is metadata only.
func ProposeModelRetirement(c *gin.Context) {
	var req struct {
		ModelName    string `json:"model_name"`
		Source       string `json:"source"`
		OfficialDate string `json:"official_date"`
		Replacement  string `json:"replacement"`
	}
	if c.ShouldBindJSON(&req) != nil || !officialRetirementLink(req.Source) ||
		!retirementID.MatchString(req.ModelName) || req.OfficialDate == "" || retirementDate(req.OfficialDate) != req.OfficialDate ||
		req.Replacement != "" && (!retirementID.MatchString(req.Replacement) || req.Replacement == req.ModelName) {
		common.ApiErrorMsg(c, "请检查精确型号、原厂公告链接和日期")
		return
	}
	catalog, err := retirementCatalog(c.Request.Context())
	if err != nil {
		retirementUnavailable(c)
		return
	}
	if !catalog[req.ModelName] {
		common.ApiErrorMsg(c, "仅支持站内已有的精确型号")
		return
	}
	created, err := model.ProposeRetirement(model.ModelRetirement{ModelName: req.ModelName, Source: req.Source, OfficialDate: req.OfficialDate, Replacement: req.Replacement}, c.GetInt("id"))
	if err != nil {
		retirementUnavailable(c)
		return
	}
	if !created {
		common.ApiErrorMsg(c, "该型号已有记录，请在下架管理中查看")
		return
	}
	common.ApiSuccess(c, true)
}

func retirementConflict(c *gin.Context) {
	c.JSON(http.StatusConflict, gin.H{"success": false, "message": "记录已更新或生效时间无效，请刷新后重新确认"})
}

func DecideModelRetirement(c *gin.Context) {
	var req struct {
		Targets     model.RetirementSelection `json:"targets"`
		Revision    int                       `json:"revision"`
		Action      string                    `json:"action"`
		EffectiveAt int64                     `json:"effective_at"`
	}
	if c.ShouldBindJSON(&req) != nil {
		common.ApiErrorMsg(c, "无效的下架操作")
		return
	}
	if raw := c.Param("id"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 || req.Targets != nil {
			common.ApiErrorMsg(c, "无效的下架操作")
			return
		}
		req.Targets = model.RetirementSelection{{ID: id, Revision: req.Revision}}
	}
	err := model.DecideRetirements(req.Targets, c.GetInt("id"), req.Action, req.EffectiveAt, time.Now().Unix())
	if errors.Is(err, model.ErrRetirementConflict) {
		retirementConflict(c)
		return
	}
	if err != nil {
		retirementUnavailable(c)
		return
	}
	// A canceled browser request must not delay publication of a committed change.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := model.RefreshRetirements(ctx); err != nil {
		common.ApiErrorMsg(c, "操作已记录，规则刷新延迟，请核对状态")
		return
	}
	common.ApiSuccess(c, true)
}

// Only Root can open a cross-channel usage breakdown. Never return raw logs,
// channel identifiers, provider diagnostics, credentials or customer identities.
func RetirementImpact(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 8*time.Second)
	defer cancel()
	db := model.DB.WithContext(ctx)
	var events []model.ModelRetirementEvent
	var names []string
	var revision int
	if raw := c.Param("id"); raw != "" {
		id, err := strconv.Atoi(raw)
		if err != nil || id <= 0 {
			common.ApiErrorMsg(c, "无效的下架记录")
			return
		}
		var r model.ModelRetirement
		if db.First(&r, id).Error != nil || db.Where("retirement_id = ?", id).Order("id DESC").Find(&events).Error != nil {
			retirementUnavailable(c)
			return
		}
		names, revision = []string{r.ModelName}, r.Revision
	} else {
		var req struct {
			Targets model.RetirementSelection `json:"targets"`
			Status  string                    `json:"status"`
		}
		if c.ShouldBindJSON(&req) != nil || !req.Targets.Valid() {
			common.ApiErrorMsg(c, "无效的下架记录")
			return
		}
		ids := make([]int, 0, len(req.Targets))
		revisions := make(map[int]int, len(req.Targets))
		for _, target := range req.Targets {
			ids = append(ids, target.ID)
			revisions[target.ID] = target.Revision
		}
		var rows []model.ModelRetirement
		if db.Where("id IN ?", ids).Find(&rows).Error != nil {
			retirementUnavailable(c)
			return
		}
		if len(rows) != len(ids) {
			retirementConflict(c)
			return
		}
		now := time.Now().Unix()
		for _, row := range rows {
			if revisions[row.ID] != row.Revision || row.Status(now) != req.Status {
				retirementConflict(c)
				return
			}
			names = append(names, row.ModelName)
		}
	}
	var channels []model.Channel
	if db.Select("models", "model_mapping", "group").Where("status = ?", common.ChannelStatusEnabled).Find(&channels).Error != nil {
		retirementUnavailable(c)
		return
	}
	references := model.ChannelReferenceFilter(names)
	groups := map[string]bool{}
	count := 0
	for i := range channels {
		ch := &channels[i]
		if !references(ch) {
			continue
		}
		count++
		for _, group := range ch.GetGroups() {
			if g := strings.TrimSpace(group); g != "" {
				groups[g] = true
			}
		}
	}
	var usage struct {
		Calls int64 `json:"calls"`
		Users int64 `json:"users"`
		Quota int64 `json:"quota"`
	}
	if model.LOG_DB == nil || model.LOG_DB.WithContext(ctx).Model(&model.Log{}).
		Select("COUNT(*) AS calls, COUNT(DISTINCT user_id) AS users, COALESCE(SUM(quota),0) AS quota").
		Where("type = ? AND model_name IN ? AND created_at >= ?", model.LogTypeConsume, names, time.Now().Add(-7*24*time.Hour).Unix()).Scan(&usage).Error != nil {
		retirementUnavailable(c)
		return
	}
	common.ApiSuccess(c, gin.H{"channels": count, "groups": len(groups), "usage": usage, "events": events, "revision": revision})
}

// A private in-app notice, scoped to the caller's own recent consumption.
// No official evidence, channel metadata or other customers' activity leaves
// the review queue. The 24-hour reminder has its own dismissal key.
func MyRetirementNotices(c *gin.Context) {
	id := c.GetInt("id")
	now := time.Now().Unix()
	notices := []gin.H{}
	if id <= 0 || !model.HasUpcomingRetirements(now) {
		common.ApiSuccess(c, notices)
		return
	}
	var names []string
	if model.LOG_DB == nil || model.LOG_DB.WithContext(c.Request.Context()).Model(&model.Log{}).
		Where("user_id = ? AND type = ? AND created_at >= ?", id, model.LogTypeConsume, now-30*86400).Distinct("model_name").Pluck("model_name", &names).Error != nil {
		retirementUnavailable(c)
		return
	}
	role := getRequestRole(c)
	for _, name := range names {
		at := model.RetirementTime(name)
		if at <= now || at > now+7*86400 || !model.IsModelVisibleToRole(name, role) {
			continue
		}
		notices = append(notices, gin.H{"model_name": name, "effective_at": at, "final": at-now <= 86400})
	}
	common.ApiSuccess(c, notices)
}
