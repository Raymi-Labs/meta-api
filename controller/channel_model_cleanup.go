package controller

import (
	"context"
	"crypto/hmac"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

const cleanupReviewTTL = 300

// This endpoint never accepts a base URL, key, group, mapping or settings from
// the browser. Manual mode has no outbound requests at any step.
type cleanupRequest struct {
	Mode         string                `json:"mode"`
	IDs          []int                 `json:"ids"`
	Targets      []model.CleanupTarget `json:"targets"`
	Expires      int64                 `json:"expires"`
	Confirmation string                `json:"confirmation"`
	ReviewID     string                `json:"review_id"`
}

type cleanupCandidate struct {
	Model   string `json:"model"`
	Success *int64 `json:"success"`
}
type cleanupChannel struct {
	ID         int                `json:"id"`
	Name       string             `json:"name"`
	Version    string             `json:"version"`
	Status     string             `json:"status"`
	Protected  int                `json:"protected"`
	Candidates []cleanupCandidate `json:"candidates"`
}

func cleanupError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, model.ErrChannelScope):
		rejectChannelScopeForbidden(c, errMsgChannelNotFoundOrForbidden)
	case errors.Is(err, model.ErrCleanupChanged):
		c.JSON(http.StatusConflict, gin.H{"success": false, "message": "渠道或检测结果已变化，请重新预览"})
	case errors.Is(err, model.ErrCleanupLarge):
		c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "message": "请减少选择后重试"})
	case errors.Is(err, model.ErrCleanupEmpty):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "message": "每个渠道至少保留一个模型"})
	default:
		common.ApiErrorMsg(c, "操作未完成，请刷新后重试")
	}
}

// Intersect read, manage and (only for live discovery) test permissions.
// One global permission must not expand a different own-only permission.
func cleanupScope(c *gin.Context, smart bool) (*int, bool) {
	id := c.GetInt("id")
	if id <= 0 {
		rejectChannelScopeForbidden(c, "")
		return nil, false
	}
	owner := channelManageOwnerFilter(c)
	if !canReadAllChannels(c) {
		if !contextHasAdminPermission(c, constant.PermChannelReadOwn) {
			rejectChannelScopeForbidden(c, "")
			return nil, false
		}
		owner = &id
	}
	if smart && !canTestAllChannels(c) {
		if !contextHasAdminPermission(c, constant.PermChannelTestOwn) {
			rejectChannelScopeForbidden(c, "")
			return nil, false
		}
		owner = &id
	}
	return owner, true
}

func loadCleanup(c *gin.Context, preview bool) (cleanupRequest, []*model.Channel, *int, bool) {
	var req cleanupRequest
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 512<<10)
	if c.ShouldBindJSON(&req) != nil || (req.Mode != "smart" && req.Mode != "manual") {
		common.ApiErrorMsg(c, "参数错误")
		return req, nil, nil, false
	}
	owner, ok := cleanupScope(c, req.Mode == "smart")
	if !ok {
		return req, nil, nil, false
	}
	if !preview {
		req.IDs = nil
		count := 0
		for _, target := range req.Targets {
			req.IDs = append(req.IDs, target.ID)
			count += len(target.Models)
		}
		if count > model.MaxCleanupModels || count == 0 {
			common.ApiErrorMsg(c, "参数错误")
			return req, nil, nil, false
		}
	}
	if len(req.IDs) == 0 || len(req.IDs) > model.MaxCleanupChannels || slices.Min(req.IDs) <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return req, nil, nil, false
	}
	rows, err := model.CleanupChannels(c.Request.Context(), req.IDs, owner)
	if err != nil {
		cleanupError(c, err)
		return req, nil, nil, false
	}
	return req, rows, owner, true
}

func cleanupCanDiscover(ch *model.Channel) bool {
	if ch.ChannelInfo.IsMultiKey || ch.Status != common.ChannelStatusEnabled {
		return false
	}
	// Same supported directory types as MODEL_FETCHABLE_CHANNEL_TYPES.
	switch ch.Type {
	case constant.ChannelTypeOpenAI, constant.ChannelTypeOllama, constant.ChannelTypeAnthropic, constant.ChannelTypeCohere,
		constant.ChannelTypeAli, constant.ChannelTypeZhipu_v4, constant.ChannelTypePerplexity, constant.ChannelTypeGemini,
		constant.ChannelTypeVolcEngine, constant.ChannelTypeXinference, constant.ChannelTypeMoonshot, constant.ChannelTypeOpenRouter,
		constant.ChannelTypeTencent, constant.ChannelTypeLingYiWanWu, constant.ChannelTypeSiliconFlow, constant.ChannelTypeMistral,
		constant.ChannelTypeXai, constant.ChannelTypeDeepSeek, constant.ChannelTypeNewAPI:
		return true
	}
	return false
}

// A catalog is evidence of absence only for the selected channel. Never use
// the editor's anonymous/built-in fallback, an empty list or a disjoint list.
func cleanupCandidates(ctx context.Context, ch *model.Channel, smart bool) cleanupChannel {
	result := cleanupChannel{ID: ch.Id, Name: ch.Name, Candidates: []cleanupCandidate{}}
	blocked, err := ch.CleanupProtected()
	if err != nil {
		result.Status = "invalid"
		return result
	}
	names := ch.GetModels()
	for _, name := range names {
		if blocked[name] {
			result.Protected++
		}
	}
	if smart {
		if ctx.Err() != nil {
			result.Status = "failed"
			return result
		}
		if !cleanupCanDiscover(ch) {
			result.Status = "unsupported"
			return result
		}
		if (ch.Setting != nil && *ch.Setting != "" && common.UnmarshalJsonStr(*ch.Setting, &dto.ChannelSettings{}) != nil) || (ch.HeaderOverride != nil && *ch.HeaderOverride != "" && common.UnmarshalJsonStr(*ch.HeaderOverride, &map[string]string{}) != nil) {
			result.Status = "invalid"
			return result
		}
		remote, err := fetchChannelCatalog(ctx, ch, true)
		if err != nil || len(remote) == 0 {
			result.Status = "failed"
			return result
		}
		mapping := normalizeChannelModelMapping(ch)
		_, missing := collectPendingUpstreamModelChangesFromModels(names, remote, nil, mapping)
		matched := false
		listed := map[string]bool{}
		for _, name := range remote {
			listed[name] = true
		}
		for _, name := range names {
			if listed[name] || listed[mapping[name]] {
				matched = true
				break
			}
		}
		if !matched && len(missing) > 0 {
			result.Status = "disjoint"
			return result
		}
		names = missing
	}
	result.Version = ch.CleanupVersion()
	for _, name := range names {
		if blocked[name] {
			continue
		}
		result.Candidates = append(result.Candidates, cleanupCandidate{Model: name})
	}
	return result
}

func discoverCleanup(parent context.Context, rows []*model.Channel, smart bool) []cleanupChannel {
	ctx, cancel := context.WithTimeout(parent, 45*time.Second)
	defer cancel()
	result := make([]cleanupChannel, len(rows))
	jobs := make(chan int, len(rows))
	for i := range rows {
		jobs <- i
	}
	close(jobs)
	var wg sync.WaitGroup
	for range min(4, len(rows)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				result[i] = cleanupCandidates(ctx, rows[i], smart)
			}
		}()
	}
	wg.Wait()
	return result
}

func PreviewChannelCleanup(c *gin.Context) {
	req, rows, owner, ok := loadCleanup(c, true)
	if !ok {
		return
	}
	result := discoverCleanup(c.Request.Context(), rows, req.Mode == "smart")
	counts, err := model.CleanupSuccessCounts(c.Request.Context(), req.IDs, common.GetTimestamp())
	if err != nil {
		counts = nil
	}
	// Do not reveal the preview after a transfer while a slow catalog was loading.
	current, err := model.CleanupChannels(c.Request.Context(), req.IDs, owner)
	if err != nil {
		cleanupError(c, err)
		return
	}
	for i, ch := range current {
		if ch.CleanupVersion() != rows[i].CleanupVersion() {
			cleanupError(c, model.ErrCleanupChanged)
			return
		}
		if counts != nil {
			for j, r := range result[i].Candidates {
				v := counts[ch.Id][r.Model]
				result[i].Candidates[j].Success = &v
			}
		}
	}
	common.ApiSuccess(c, result)
}

// A short-lived confirmation binds the actor and exact set to both route
// coverage and usage risk. A new first success invalidates the review.
func cleanupConfirmation(actor int, req cleanupRequest, lost []model.CleanupImpact, used []bool, unknown bool) string {
	b, _ := common.Marshal([]any{actor, req.Mode, req.ReviewID, req.Expires, req.Targets, lost, used, unknown})
	return common.GenerateHMAC("channel-cleanup-review:v1:" + string(b))
}

func ReviewChannelCleanup(c *gin.Context) { processCleanup(c, false) }
func ApplyChannelCleanup(c *gin.Context)  { processCleanup(c, true) }
func processCleanup(c *gin.Context, apply bool) {
	req, rows, owner, ok := loadCleanup(c, false)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	actor := c.GetInt("id")
	lost, err := model.ReviewCleanup(ctx, rows, req.Targets)
	if err != nil {
		cleanupError(c, err)
		return
	}
	now := common.GetTimestamp()
	if apply && (req.Expires <= now || req.Expires > now+cleanupReviewTTL || len(req.Confirmation) != 64 || len(req.ReviewID) != 32) {
		cleanupError(c, model.ErrCleanupChanged)
		return
	}
	if apply && req.Mode == "smart" {
		current := discoverCleanup(ctx, rows, true)
		for i, ch := range current {
			available := map[string]bool{}
			for _, r := range ch.Candidates {
				available[r.Model] = true
			}
			for _, name := range req.Targets[i].Models {
				if !available[name] {
					cleanupError(c, model.ErrCleanupChanged)
					return
				}
			}
		}
	}
	counts, err := model.CleanupSuccessCounts(ctx, req.IDs, common.GetTimestamp())
	if err != nil {
		counts = nil
	}
	used := 0
	var recent []bool
	for _, t := range req.Targets {
		for _, name := range t.Models {
			recent = append(recent, counts[t.ID][name] > 0)
			if counts[t.ID][name] > 0 {
				used++
			}
		}
	}
	if !apply {
		req.ReviewID = common.GetUUID()
		req.Expires = now + cleanupReviewTTL
		common.ApiSuccess(c, gin.H{
			"review_id": req.ReviewID, "lost": lost, "used": used, "unknown": counts == nil, "expires": req.Expires,
			"confirmation": cleanupConfirmation(actor, req, lost, recent, counts == nil),
		})
		return
	}
	proof := cleanupConfirmation(actor, req, lost, recent, counts == nil)
	if req.Expires <= common.GetTimestamp() || !hmac.Equal([]byte(req.Confirmation), []byte(proof)) {
		cleanupError(c, model.ErrCleanupChanged)
		return
	}
	batch, err := model.ApplyCleanup(ctx, actor, owner, req.Mode, req.ReviewID, req.Targets, lost)
	if err != nil {
		cleanupError(c, err)
		return
	}
	model.InitChannelCache()
	model.RefreshPricing()
	common.ApiSuccess(c, gin.H{"id": batch})
}

func ChannelCleanupHistory(c *gin.Context) {
	owner, ok := cleanupScope(c, false)
	if !ok {
		return
	}
	items, err := model.CleanupHistory(c.Request.Context(), c.GetInt("id"), owner)
	if err != nil {
		cleanupError(c, err)
		return
	}
	common.ApiSuccess(c, items)
}

func UndoChannelCleanup(c *gin.Context) {
	owner, ok := cleanupScope(c, false)
	if !ok {
		return
	}
	var req struct {
		ID int `json:"id"`
	}
	if c.ShouldBindJSON(&req) != nil || req.ID <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if err := model.UndoCleanup(c.Request.Context(), c.GetInt("id"), owner, req.ID); err != nil {
		cleanupError(c, err)
		return
	}
	model.InitChannelCache()
	model.RefreshPricing()
	common.ApiSuccess(c, nil)
}
