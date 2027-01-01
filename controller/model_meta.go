package controller

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

// Keep added fields presence-aware so older full-update clients do not erase
// curated display metadata. Explicit empty strings, zero, and [] clear values.
type modelMetaRequest struct {
	Reasoning            json.RawMessage               `json:"reasoning_profile"`
	FunctionOverrides    *model.ModelFunctionOverrides `json:"function_overrides"`
	DescriptionOverrides map[string]*string            `json:"description_overrides"`
	CapabilityOverrides  map[string]*bool              `json:"capability_overrides"`
	Description          *string                       `json:"description"`
	Tags                 *string                       `json:"tags"`
	VendorID             *int                          `json:"vendor_id"`
	model.Model
	FAQ              *model.ModelFAQ          `json:"faq"`
	OfficialPricing  *model.OfficialPricing   `json:"official_pricing"`
	DisplayName      *string                  `json:"display_name"`
	ReleaseDate      *string                  `json:"release_date"`
	MaxOutputTokens  *int64                   `json:"max_output_tokens"`
	Capabilities     *model.ModelCapabilities `json:"capabilities"`
	ContextLength    *int64                   `json:"context_length"`
	InputModalities  *model.ModelModalities   `json:"input_modalities"`
	OutputModalities *model.ModelModalities   `json:"output_modalities"`
}

func (request modelMetaRequest) withDisplayMetadata(existing *model.Model) (model.Model, error) {
	m := request.Model
	if existing != nil {
		m.ReasoningProfile = existing.ReasoningProfile
	}
	if request.Reasoning != nil {
		m.ReasoningProfile = nil
		if err := common.Unmarshal(request.Reasoning, &m.ReasoningProfile); err != nil {
			return m, err
		}
		if err := m.ReasoningProfile.Validate(); err != nil {
			return m, err
		}
	}
	if m.NameRule != model.NameRuleExact && m.ReasoningProfile != nil {
		if request.Reasoning != nil {
			return m, errors.New("推理档位仅支持精确匹配模型")
		}
		m.ReasoningProfile = nil
	}
	m.DescriptionOverrides = nil
	if existing != nil {
		m.Description, m.Tags, m.VendorID = existing.Description, existing.Tags, existing.VendorID
		m.DescriptionOverrides = existing.DescriptionOverrides.Clone()
		m.FAQ = existing.FAQ.Clone()
		m.FunctionOverrides = existing.FunctionOverrides.Clone()
		m.OfficialPricing = existing.OfficialPricing
		m.DisplayName = existing.DisplayName
		m.ReleaseDate = existing.ReleaseDate
		m.MaxOutputTokens = existing.MaxOutputTokens
		m.Capabilities = existing.Capabilities.Clone()
		m.ContextLength = existing.ContextLength
		m.InputModalities = existing.InputModalities
		m.OutputModalities = existing.OutputModalities
	}
	if err := model.ValidateDescriptionOverrides(request.DescriptionOverrides); err != nil {
		return m, err
	}
	if m.DescriptionOverrides == nil {
		m.DescriptionOverrides = model.ModelDescriptions{}
	}
	for locale, text := range request.DescriptionOverrides {
		if text == nil || strings.TrimSpace(*text) == "" {
			delete(m.DescriptionOverrides, locale)
		} else {
			m.DescriptionOverrides[locale] = strings.TrimSpace(*text)
		}
	}
	if request.Description != nil {
		m.Description = *request.Description
	}
	if request.Tags != nil {
		m.Tags = *request.Tags
	}
	if request.VendorID != nil {
		m.VendorID = *request.VendorID
	}
	if request.FunctionOverrides != nil {
		m.FunctionOverrides = request.FunctionOverrides.Clone()
	}
	if request.FAQ != nil {
		m.FAQ = request.FAQ.Clone()
	}
	if request.OfficialPricing != nil {
		m.OfficialPricing = *request.OfficialPricing
	}
	if request.DisplayName != nil {
		m.DisplayName = *request.DisplayName
	}
	if request.ReleaseDate != nil {
		m.ReleaseDate = *request.ReleaseDate
	}
	if request.MaxOutputTokens != nil {
		m.MaxOutputTokens = *request.MaxOutputTokens
	}
	if request.Capabilities != nil {
		m.Capabilities = request.Capabilities.Clone()
	}
	if request.ContextLength != nil {
		m.ContextLength = *request.ContextLength
	}
	if request.InputModalities != nil {
		m.InputModalities = *request.InputModalities
	}
	if request.OutputModalities != nil {
		m.OutputModalities = *request.OutputModalities
	}
	if len(request.CapabilityOverrides) > 0 {
		if m.Capabilities == nil {
			m.Capabilities = model.ModelCapabilities{}
		}
		for key, value := range request.CapabilityOverrides {
			if value == nil {
				delete(m.Capabilities, key)
			} else {
				m.Capabilities[key] = *value
			}
		}
		keys := model.ModelCapabilities{}
		for key := range request.CapabilityOverrides {
			keys[key] = false
		}
		if err := keys.Validate(); err != nil {
			return m, err
		}
	}
	err := m.NormalizeDisplayMetadata()
	return m, err
}

// Omitted automatic fields are excluded from the UPDATE itself, so a sync
// completing after the handler's read cannot be replaced by an old form value.
func (request modelMetaRequest) omittedMetadataFields() []string {
	var out []string
	for _, field := range []struct {
		name    string
		omitted bool
	}{
		{"description_overrides", len(request.DescriptionOverrides) == 0},
		{"reasoning_profile", request.Reasoning == nil},
		{"description", request.Description == nil}, {"tags", request.Tags == nil}, {"vendor_id", request.VendorID == nil},
		{"official_pricing", request.OfficialPricing == nil}, {"release_date", request.ReleaseDate == nil},
		{"context_length", request.ContextLength == nil}, {"max_output_tokens", request.MaxOutputTokens == nil},
		{"capabilities", request.Capabilities == nil && len(request.CapabilityOverrides) == 0}, {"input_modalities", request.InputModalities == nil}, {"output_modalities", request.OutputModalities == nil},
		{"function_overrides", request.FunctionOverrides == nil},
		{"faq", request.FAQ == nil}, {"display_name", request.DisplayName == nil},
	} {
		if field.omitted {
			out = append(out, field.name)
		}
	}
	return out
}

// GetAllModelsMeta 获取模型列表（分页）
func GetAllModelsMeta(c *gin.Context) {
	getModelsMetaPage(c, "", "")
}

func SearchModelsMeta(c *gin.Context) {
	getModelsMetaPage(c, c.Query("keyword"), c.Query("vendor"))
}

func getModelsMetaPage(c *gin.Context, keyword, vendor string) {
	if _, err := reconcileModelCatalog(c.Request.Context()); err != nil {
		common.ApiError(c, err)
		return
	}
	pageInfo := common.GetPageQuery(c)
	var missing map[string]bool
	if c.Query("missing_official_price") == "true" {
		missing = publicOfficialPriceGaps()
	}
	page, err := model.GetModelManagementPageForNames(c.Request.Context(), keyword, vendor, pageInfo.GetStartIdx(), pageInfo.GetPageSize(), missing)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	enrichModels(c, page.Items)
	common.ApiSuccess(c, gin.H{
		"items": page.Items, "total": page.Total, "page": pageInfo.GetPage(), "page_size": pageInfo.GetPageSize(),
		"vendor_counts": page.VendorCounts, "vendors": page.Vendors,
	})
}

// GetModelMeta 根据 ID 获取单条模型信息
func GetModelMeta(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	var m model.Model
	if err := model.DB.First(&m, id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	if c.Query("refresh_metadata") == "true" {
		refreshModelMetadataForEditor(c.Request.Context(), &m)
	}
	enrichModels(c, []*model.Model{&m})
	common.ApiSuccess(c, &m)
}

// CreateModelMeta 新建模型
func CreateModelMeta(c *gin.Context) {
	var request modelMetaRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	m, err := request.withDisplayMetadata(nil)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if m.ModelName == "" {
		common.ApiErrorMsg(c, "模型名称不能为空")
		return
	}
	// 名称冲突检查
	if dup, err := model.IsModelNameDuplicated(0, m.ModelName); err != nil {
		common.ApiError(c, err)
		return
	} else if dup {
		common.ApiErrorMsg(c, "模型名称已存在")
		return
	}

	if err := m.Insert(); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RefreshPricing()
	select {
	case modelCatalogChanged <- struct{}{}:
	default:
	}
	common.ApiSuccess(c, &m)
}

// UpdateModelMeta 更新模型
func UpdateModelMeta(c *gin.Context) {
	statusOnly := c.Query("status_only") == "true"
	refreshMetadata := false

	var request modelMetaRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		common.ApiError(c, err)
		return
	}
	m := request.Model
	if m.Id == 0 {
		common.ApiErrorMsg(c, "缺少模型 ID")
		return
	}

	if statusOnly {
		// 只更新状态，防止误清空其他字段
		if err := model.DB.Model(&model.Model{}).Where("id = ?", m.Id).Update("status", m.Status).Error; err != nil {
			common.ApiError(c, err)
			return
		}
	} else {
		var existing model.Model
		if err := model.DB.First(&existing, m.Id).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		var err error
		m, err = request.withDisplayMetadata(&existing)
		refreshMetadata = m.SyncOfficial == 1 && (existing.SyncOfficial == 0 || m.ModelName != existing.ModelName)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		// 名称冲突检查
		if dup, err := model.IsModelNameDuplicated(m.Id, m.ModelName); err != nil {
			common.ApiError(c, err)
			return
		} else if dup {
			common.ApiErrorMsg(c, "模型名称已存在")
			return
		}

		if err := m.UpdateWithLocalizedMetadata(request.omittedMetadataFields(), request.CapabilityOverrides, request.DescriptionOverrides); err != nil {
			common.ApiError(c, err)
			return
		}
	}
	model.RefreshPricing()
	if refreshMetadata {
		select {
		case modelCatalogChanged <- struct{}{}:
		default:
		}
	}
	common.ApiSuccess(c, &m)
}

// DeleteModelMeta 删除模型
func DeleteModelMeta(c *gin.Context) {
	idStr := c.Param("id")
	id, err := strconv.Atoi(idStr)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if err := model.DB.Delete(&model.Model{}, id).Error; err != nil {
		common.ApiError(c, err)
		return
	}
	model.RefreshPricing()
	common.ApiSuccess(c, nil)
}

// enrichModels 批量填充附加信息：端点、渠道、分组、计费类型，避免 N+1 查询
func enrichModels(c *gin.Context, models []*model.Model) {
	_ = model.FillModelDescriptionTranslations(context.Background(), models)
	_ = model.FillModelFAQTranslations(context.Background(), models)
	for _, m := range models {
		if m != nil {
			m.AttributeSources = m.DisplayAttributeSources()
		}
	}
	if len(models) == 0 {
		return
	}

	// 1) 拆分精确与规则匹配
	exactNames := make([]string, 0)
	exactIdx := make(map[string][]int) // modelName -> indices in models
	ruleIndices := make([]int, 0)
	for i, m := range models {
		if m == nil {
			continue
		}
		if m.NameRule == model.NameRuleExact {
			exactNames = append(exactNames, m.ModelName)
			exactIdx[m.ModelName] = append(exactIdx[m.ModelName], i)
		} else {
			ruleIndices = append(ruleIndices, i)
		}
	}

	if profiles, err := model.VisibleReasoningProfiles(exactNames); err == nil {
		for name, indices := range exactIdx {
			for _, i := range indices {
				m := models[i]
				p := profiles[name]
				switch {
				case m.ReasoningProfile != nil && m.ReasoningProfile.Validate() != nil:
					m.ReasoningCatalogIssue = "invalid"
				case p != nil && len(p.UnadaptedLevels) > 0:
					m.ReasoningCatalogIssue = "unadapted"
				case p == nil && m.Capabilities["reasoning"]:
					m.ReasoningCatalogIssue = "missing"
				}
			}
		}
	}

	// 2) 批量查询精确模型的绑定渠道
	// model.read alone grants the catalog, not channel names. Scope both exact
	// and rule-based matches before DISTINCT so shared model names remain safe.
	var owner *int
	if userID, scoped := channelReadScopeOwnerID(c); scoped {
		if !contextHasAdminPermission(c, constant.PermChannelReadOwn) {
			userID = -1
		}
		owner = &userID
	}
	channelsByModel, _ := model.GetBoundChannelsByModelsMap(exactNames, owner)

	// 3) 精确模型：端点从缓存、渠道批量映射、分组/计费类型从缓存
	for name, indices := range exactIdx {
		chs := channelsByModel[name]
		for _, idx := range indices {
			mm := models[idx]
			if mm.Endpoints == "" {
				eps := model.GetModelSupportEndpointTypes(mm.ModelName)
				if b, err := common.Marshal(eps); err == nil {
					mm.Endpoints = string(b)
				}
			}
			mm.BoundChannels = chs
			mm.EnableGroups = model.GetModelEnableGroups(mm.ModelName)
			mm.QuotaTypes = model.GetModelQuotaTypes(mm.ModelName)
		}
	}

	if len(ruleIndices) == 0 {
		return
	}

	// 4) 一次性读取定价缓存，内存匹配所有规则模型
	pricings := model.GetPricing()

	// 为全部规则模型收集匹配名集合、端点并集、分组并集、配额集合
	matchedNamesByIdx := make(map[int][]string)
	endpointSetByIdx := make(map[int]map[constant.EndpointType]struct{})
	groupSetByIdx := make(map[int]map[string]struct{})
	quotaSetByIdx := make(map[int]map[int]struct{})

	for _, p := range pricings {
		for _, idx := range ruleIndices {
			mm := models[idx]
			var matched bool
			switch mm.NameRule {
			case model.NameRulePrefix:
				matched = strings.HasPrefix(p.ModelName, mm.ModelName)
			case model.NameRuleSuffix:
				matched = strings.HasSuffix(p.ModelName, mm.ModelName)
			case model.NameRuleContains:
				matched = strings.Contains(p.ModelName, mm.ModelName)
			}
			if !matched {
				continue
			}
			matchedNamesByIdx[idx] = append(matchedNamesByIdx[idx], p.ModelName)

			es := endpointSetByIdx[idx]
			if es == nil {
				es = make(map[constant.EndpointType]struct{})
				endpointSetByIdx[idx] = es
			}
			for _, et := range p.SupportedEndpointTypes {
				es[et] = struct{}{}
			}

			gs := groupSetByIdx[idx]
			if gs == nil {
				gs = make(map[string]struct{})
				groupSetByIdx[idx] = gs
			}
			for _, g := range p.EnableGroup {
				gs[g] = struct{}{}
			}

			qs := quotaSetByIdx[idx]
			if qs == nil {
				qs = make(map[int]struct{})
				quotaSetByIdx[idx] = qs
			}
			qs[p.QuotaType] = struct{}{}
		}
	}

	// 5) 汇总所有匹配到的模型名称，批量查询一次渠道
	allMatchedSet := make(map[string]struct{})
	for _, names := range matchedNamesByIdx {
		for _, n := range names {
			allMatchedSet[n] = struct{}{}
		}
	}
	allMatched := make([]string, 0, len(allMatchedSet))
	for n := range allMatchedSet {
		allMatched = append(allMatched, n)
	}
	matchedChannelsByModel, _ := model.GetBoundChannelsByModelsMap(allMatched, owner)

	// 6) 回填每个规则模型的并集信息
	for _, idx := range ruleIndices {
		mm := models[idx]

		// 端点并集 -> 序列化
		if es, ok := endpointSetByIdx[idx]; ok && mm.Endpoints == "" {
			eps := make([]constant.EndpointType, 0, len(es))
			for et := range es {
				eps = append(eps, et)
			}
			if b, err := common.Marshal(eps); err == nil {
				mm.Endpoints = string(b)
			}
		}

		// 分组并集
		if gs, ok := groupSetByIdx[idx]; ok {
			groups := make([]string, 0, len(gs))
			for g := range gs {
				groups = append(groups, g)
			}
			mm.EnableGroups = groups
		}

		// 配额类型集合（保持去重并排序）
		if qs, ok := quotaSetByIdx[idx]; ok {
			arr := make([]int, 0, len(qs))
			for k := range qs {
				arr = append(arr, k)
			}
			sort.Ints(arr)
			mm.QuotaTypes = arr
		}

		// 渠道并集
		names := matchedNamesByIdx[idx]
		channelSet := make(map[string]model.BoundChannel)
		for _, n := range names {
			for _, ch := range matchedChannelsByModel[n] {
				key := ch.Name + "_" + strconv.Itoa(ch.Type)
				channelSet[key] = ch
			}
		}
		if len(channelSet) > 0 {
			chs := make([]model.BoundChannel, 0, len(channelSet))
			for _, ch := range channelSet {
				chs = append(chs, ch)
			}
			mm.BoundChannels = chs
		}

		// 匹配信息
		mm.MatchedModels = names
		mm.MatchedCount = len(names)
	}
}
