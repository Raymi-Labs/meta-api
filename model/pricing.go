package model

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
)

type Pricing struct {
	NoDiscount               bool                            `json:"no_discount"`
	OfficialPricingReview    *OfficialPricingReview          `json:"official_pricing_review,omitempty"`
	FunctionOverrides        ModelFunctionOverrides          `json:"function_overrides"`
	DescriptionTranslations  ModelDescriptions               `json:"description_translations,omitempty"`
	FAQ                      ModelFAQ                        `json:"faq"`
	OfficialPricing          OfficialPricing                 `json:"official_pricing"`
	ModelName                string                          `json:"model_name"`
	DisplayName              string                          `json:"display_name"`
	ReleaseDate              string                          `json:"release_date"`
	MaxOutputTokens          int64                           `json:"max_output_tokens"`
	Capabilities             ModelCapabilities               `json:"capabilities"`
	AttributeSources         map[string]ModelAttributeSource `json:"attribute_sources,omitempty"`
	ContextLength            int64                           `json:"context_length"`
	InputModalities          ModelModalities                 `json:"input_modalities"`
	OutputModalities         ModelModalities                 `json:"output_modalities"`
	Description              string                          `json:"description,omitempty"`
	Icon                     string                          `json:"icon,omitempty"`
	Tags                     string                          `json:"tags,omitempty"`
	VendorID                 int                             `json:"vendor_id,omitempty"`
	QuotaType                int                             `json:"quota_type"`
	ModelRatio               float64                         `json:"model_ratio"`
	ModelPrice               float64                         `json:"model_price"`
	AudioDurationPrice       float64                         `json:"audio_duration_price"`
	OwnerBy                  string                          `json:"owner_by"`
	CompletionRatio          float64                         `json:"completion_ratio"`
	SupportsCacheRead        bool                            `json:"supports_cache_read"`
	CacheRatio               float64                         `json:"cache_ratio"`
	SupportsCacheCreation    bool                            `json:"supports_cache_creation"`
	CacheCreationRatio       float64                         `json:"cache_creation_ratio"`
	SupportsCacheCreationTTL bool                            `json:"supports_cache_creation_ttl"`
	CacheCreationRatio1h     float64                         `json:"cache_creation_ratio_1h"`
	EnableGroup              []string                        `json:"enable_groups"`
	SupportedEndpointTypes   []constant.EndpointType         `json:"supported_endpoint_types"`
	BillingMode              string                          `json:"billing_mode,omitempty"`
	BillingExpr              string                          `json:"billing_expr,omitempty"`
	PricingVersion           string                          `json:"pricing_version,omitempty"`

	H3InputPrices *ratio_setting.H3VideoInputPrices `json:"h3_input_prices,omitempty"`
}

type PricingVendor struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Icon        string `json:"icon,omitempty"`
}

// PricingCatalog is published as a unit. Treat its slices, maps and nested
// values as read-only. Apply user-specific filters to copies.
type PricingCatalog struct {
	Models    []Pricing
	Vendors   []PricingVendor
	Endpoints map[string]common.EndpointInfo
	refreshed time.Time
	// Includes models omitted from pricing by disabled metadata. Their
	// presence must not force a new catalog build on every editor open.
	sourceModels map[string]struct{}
}

func (c *PricingCatalog) fresh(required map[string][]string) bool {
	if c == nil || (required == nil && len(c.Models) == 0) || time.Since(c.refreshed) > time.Minute {
		return false
	}
	for name := range required {
		if _, ok := c.sourceModels[name]; !ok {
			return false
		}
	}
	return true
}

var (
	currentPricing    atomic.Pointer[PricingCatalog]
	updatePricingLock sync.Mutex

	// 缓存映射：模型名 -> 启用分组 / 计费类型
	modelEnableGroups     = make(map[string][]string)
	modelQuotaTypeMap     = make(map[string]int)
	videoTimingModels     = make(map[string]bool)
	modelEnableGroupsLock = sync.RWMutex{}
)

var (
	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	modelSupportEndpointsLock = sync.RWMutex{}
)

// GetPricingCatalog binds model vendor IDs and endpoint types to the
// metadata from the same refresh. Concurrent readers can use a warm snapshot.
func GetPricingCatalog() PricingCatalog {
	catalog, _ := getPricingCatalog(nil)
	return catalog
}

// ChannelGroupCatalog reads live bindings, including those hidden from the
// viewer. Only use the shared snapshot for model metadata and vendor identity.
func ChannelGroupCatalog() (PricingCatalog, map[string][]string, error) {
	pairs, err := enabledChannelModelGroups(nil)
	if err != nil {
		return PricingCatalog{}, nil, err
	}
	groups := make(map[string][]string)
	for pair := range pairs {
		groups[pair.Model] = append(groups[pair.Model], pair.Group)
	}
	if len(groups) == 0 {
		return PricingCatalog{}, groups, nil
	}
	catalog, err := getPricingCatalog(groups)
	return catalog, groups, err
}

func getPricingCatalog(required map[string][]string) (PricingCatalog, error) {
	if cached := currentPricing.Load(); cached.fresh(required) {
		return *cached, nil
	}

	updatePricingLock.Lock()
	defer updatePricingLock.Unlock()
	if cached := currentPricing.Load(); cached.fresh(required) {
		return *cached, nil
	}
	modelSupportEndpointsLock.Lock()
	defer modelSupportEndpointsLock.Unlock()
	err := updatePricing()
	if cached := currentPricing.Load(); cached != nil {
		return *cached, err
	}
	return PricingCatalog{}, err
}

func GetPricing() []Pricing {
	return GetPricingCatalog().Models
}

func GetVendors() []PricingVendor {
	return GetPricingCatalog().Vendors
}

func HasVideoTaskTiming(name string) bool {
	modelEnableGroupsLock.RLock()
	video, found := videoTimingModels[name]
	modelEnableGroupsLock.RUnlock()
	if found {
		return video
	}
	return common.IsVideoGenerationModel(name)
}

func GetModelSupportEndpointTypes(model string) []constant.EndpointType {
	if model == "" {
		return make([]constant.EndpointType, 0)
	}
	modelSupportEndpointsLock.RLock()
	defer modelSupportEndpointsLock.RUnlock()
	if endpoints, ok := modelSupportEndpointTypes[model]; ok {
		return endpoints
	}
	return make([]constant.EndpointType, 0)
}

func applyPricingCacheSupport(pricing *Pricing, modelName string) {
	if pricing == nil || pricing.QuotaType != 0 {
		return
	}

	if cacheRatio, ok := ratio_setting.GetCacheRatio(modelName); ok {
		pricing.SupportsCacheRead = true
		pricing.CacheRatio = cacheRatio
	}

	if cacheCreationRatio, ok := ratio_setting.GetCreateCacheRatio(modelName); ok {
		pricing.SupportsCacheCreation = true
		pricing.CacheCreationRatio = cacheCreationRatio
		for _, endpoint := range pricing.SupportedEndpointTypes {
			if endpoint == constant.EndpointTypeAnthropic {
				pricing.SupportsCacheCreationTTL = true
				pricing.CacheCreationRatio1h = cacheCreationRatio * ratio_setting.ClaudeCacheCreation1hMultiplier
				break
			}
		}
	}
}

func updatePricing() error {
	//modelRatios := common.GetModelRatios()
	enableAbilities, err := GetAllEnableAbilityWithChannels()
	if err != nil {
		common.SysLog(fmt.Sprintf("GetAllEnableAbilityWithChannels error: %v", err))
		return err
	}
	// 预加载模型元数据与供应商一次，避免循环查询
	var allMeta []Model
	_ = DB.Find(&allMeta).Error
	descriptionModels := make([]*Model, 0, len(allMeta))
	for i := range allMeta {
		descriptionModels = append(descriptionModels, &allMeta[i])
	}
	_ = FillModelDescriptionTranslations(context.Background(), descriptionModels)
	_ = FillModelFAQTranslations(context.Background(), descriptionModels)
	metaMap := make(map[string]*Model)
	prefixList := make([]*Model, 0)
	suffixList := make([]*Model, 0)
	containsList := make([]*Model, 0)
	for i := range allMeta {
		m := &allMeta[i]
		if m.NameRule == NameRuleExact {
			metaMap[m.ModelName] = m
		} else {
			switch m.NameRule {
			case NameRulePrefix:
				prefixList = append(prefixList, m)
			case NameRuleSuffix:
				suffixList = append(suffixList, m)
			case NameRuleContains:
				containsList = append(containsList, m)
			}
		}
	}

	// 将非精确规则模型匹配到 metaMap
	for _, m := range prefixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasPrefix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range suffixList {
		for _, pricingModel := range enableAbilities {
			if strings.HasSuffix(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}
	for _, m := range containsList {
		for _, pricingModel := range enableAbilities {
			if strings.Contains(pricingModel.Model, m.ModelName) {
				if _, exists := metaMap[pricingModel.Model]; !exists {
					metaMap[pricingModel.Model] = m
				}
			}
		}
	}

	// 预加载供应商
	var vendors []Vendor
	_ = DB.Find(&vendors).Error
	vendorMap := make(map[int]*Vendor)
	for i := range vendors {
		fillInceptionVendorDefaults(&vendors[i])
		vendorMap[vendors[i].Id] = &vendors[i]
	}

	// 初始化默认供应商映射
	initDefaultVendorMapping(metaMap, vendorMap, enableAbilities)

	// 构建对前端友好的供应商列表
	vendorsList := make([]PricingVendor, 0, len(vendorMap))
	for _, v := range vendorMap {
		vendorsList = append(vendorsList, PricingVendor{
			ID:          v.Id,
			Name:        v.Name,
			Description: NormalizePublicVendorDescription(v.Name, v.Description),
			Icon:        v.Icon,
		})
	}

	modelGroupsMap := make(map[string]*types.Set[string])

	for _, ability := range enableAbilities {
		groups, ok := modelGroupsMap[ability.Model]
		if !ok {
			groups = types.NewSet[string]()
			modelGroupsMap[ability.Model] = groups
		}
		groups.Add(ability.Group)
	}

	//这里使用切片而不是Set，因为一个模型可能支持多个端点类型，并且第一个端点是优先使用端点
	modelSupportEndpointsStr := make(map[string][]string)

	// 先根据已有能力填充原生端点
	for _, ability := range enableAbilities {
		endpoints := modelSupportEndpointsStr[ability.Model]
		channelTypes := common.GetEndpointTypesByChannelType(ability.ChannelType, ability.Model)
		for _, channelType := range channelTypes {
			if !common.StringsContains(endpoints, string(channelType)) {
				endpoints = append(endpoints, string(channelType))
			}
		}
		modelSupportEndpointsStr[ability.Model] = endpoints
	}

	// 再补充模型自定义端点：若配置有效则替换默认端点，不做合并
	for modelName, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			endpoints := make([]string, 0, len(raw))
			for k, v := range raw {
				switch v.(type) {
				case string, map[string]interface{}:
					if !common.StringsContains(endpoints, k) {
						endpoints = append(endpoints, k)
					}
				}
			}
			if len(endpoints) > 0 {
				modelSupportEndpointsStr[modelName] = endpoints
			}
		}
	}

	modelSupportEndpointTypes = make(map[string][]constant.EndpointType)
	for model, endpoints := range modelSupportEndpointsStr {
		supportedEndpoints := make([]constant.EndpointType, 0)
		for _, endpointStr := range endpoints {
			endpointType := constant.EndpointType(endpointStr)
			supportedEndpoints = append(supportedEndpoints, endpointType)
		}
		modelSupportEndpointTypes[model] = supportedEndpoints
	}

	// 构建全局 supportedEndpointMap（默认 + 自定义覆盖）
	supportedEndpointMap := make(map[string]common.EndpointInfo)
	// 1. 默认端点
	for _, endpoints := range modelSupportEndpointTypes {
		for _, et := range endpoints {
			if info, ok := common.GetDefaultEndpointInfo(et); ok {
				if _, exists := supportedEndpointMap[string(et)]; !exists {
					supportedEndpointMap[string(et)] = info
				}
			}
		}
	}
	// 2. 自定义端点（models 表）覆盖默认
	for _, meta := range metaMap {
		if strings.TrimSpace(meta.Endpoints) == "" {
			continue
		}
		var raw map[string]interface{}
		if err := common.Unmarshal([]byte(meta.Endpoints), &raw); err == nil {
			for k, v := range raw {
				switch val := v.(type) {
				case string:
					supportedEndpointMap[k] = common.EndpointInfo{Path: val, Method: "POST"}
				case map[string]interface{}:
					ep := common.EndpointInfo{Method: "POST"}
					if p, ok := val["path"].(string); ok {
						ep.Path = p
					}
					if m, ok := val["method"].(string); ok {
						ep.Method = strings.ToUpper(m)
					}
					supportedEndpointMap[k] = ep
				default:
					// ignore unsupported types
				}
			}
		}
	}

	pricingMap := make([]Pricing, 0, len(modelGroupsMap))
	sourceModels := make(map[string]struct{}, len(modelGroupsMap))
	for model, groups := range modelGroupsMap {
		sourceModels[model] = struct{}{}
		pricing := Pricing{
			H3InputPrices:          ratio_setting.GetH3VideoInputPrices(model),
			ModelName:              model,
			EnableGroup:            groups.Items(),
			SupportedEndpointTypes: modelSupportEndpointTypes[model],
		}

		// 补充模型元数据（描述、标签、供应商、状态）
		if meta, ok := metaMap[model]; ok {
			// 若模型被禁用(status!=1)，则直接跳过，不返回给前端
			if meta.Status != 1 {
				continue
			}
			if meta.NameRule == NameRuleExact && meta.ModelName == model {
				pricing.OfficialPricing = meta.ManufacturerOfficialPricing()
			}
			pricing.Description = meta.Description
			pricing.DescriptionTranslations = meta.DescriptionTranslations.Clone()
			pricing.FAQ = meta.FAQ.Clone()
			pricing.DisplayName = meta.DisplayName
			// Release dates belong to exact model IDs, never whole name patterns.
			if meta.NameRule == NameRuleExact && meta.ModelName == model && ValidModelReleaseDate(meta.ReleaseDate) {
				pricing.ReleaseDate = meta.ReleaseDate
			}
			pricing.MaxOutputTokens = meta.MaxOutputTokens
			pricing.Capabilities = meta.Capabilities.Clone()
			pricing.AttributeSources = meta.DisplayAttributeSources()
			if len(pricing.OfficialPricing.Tiers) == 0 {
				delete(pricing.AttributeSources, "official_pricing")
			}
			pricing.ContextLength = meta.ContextLength
			pricing.FunctionOverrides = meta.FunctionOverrides.Clone()
			pricing.InputModalities = append(ModelModalities{}, meta.InputModalities...)
			pricing.OutputModalities = append(ModelModalities{}, meta.OutputModalities...)
			pricing.Icon = meta.Icon
			pricing.Tags = meta.Tags
			pricing.VendorID = meta.VendorID
		}
		audioDurationPrice, findAudioDurationPrice := ratio_setting.GetAudioDurationPrice(model)
		modelPrice, findPrice := ratio_setting.GetModelPrice(model, false)
		if findAudioDurationPrice {
			pricing.AudioDurationPrice = audioDurationPrice
			pricing.QuotaType = 2
		} else if findPrice {
			pricing.ModelPrice = modelPrice
			pricing.QuotaType = 1
		} else {
			modelRatio, _, _ := ratio_setting.GetModelRatio(model)
			pricing.ModelRatio = modelRatio
			pricing.CompletionRatio = ratio_setting.GetCompletionRatio(model)
			pricing.QuotaType = 0
			applyPricingCacheSupport(&pricing, model)
		}
		if expr, ok := billing_setting.GetTieredExpr(model); ok {
			pricing.BillingMode = billing_setting.BillingModeTieredExpr
			pricing.BillingExpr = expr
		}
		pricingMap = append(pricingMap, pricing)
	}

	// 防止大更新后数据不通用
	if len(pricingMap) > 0 {
		pricingMap[0].PricingVersion = "4bb6660445d238d6528f8f0257307c1de706fe7ad132ee3faafef6c223607a80"
	}

	// 刷新缓存映射，供高并发快速查询
	modelEnableGroupsLock.Lock()
	modelEnableGroups = make(map[string][]string)
	modelQuotaTypeMap = make(map[string]int)
	videoTimingModels = make(map[string]bool, len(pricingMap))
	for _, p := range pricingMap {
		modelEnableGroups[p.ModelName] = p.EnableGroup
		modelQuotaTypeMap[p.ModelName] = p.QuotaType
		video := slices.Contains(p.SupportedEndpointTypes, constant.EndpointTypeOpenAIVideo) || slices.Contains(p.OutputModalities, "video")
		videoTimingModels[p.ModelName] = video
	}
	modelEnableGroupsLock.Unlock()

	currentPricing.Store(&PricingCatalog{
		sourceModels: sourceModels,
		Models:       pricingMap,
		Vendors:      vendorsList,
		Endpoints:    supportedEndpointMap,
		refreshed:    time.Now(),
	})
	return nil
}

// GetSupportedEndpointMap 返回全局端点到路径的映射
func GetSupportedEndpointMap() map[string]common.EndpointInfo {
	if cached := currentPricing.Load(); cached != nil {
		return cached.Endpoints
	}
	return nil
}
