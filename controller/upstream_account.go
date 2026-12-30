package controller

import (
	"errors"
	"io"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

var upstreamAccountErrorMap = map[error]string{
	model.ErrUpstreamAccountRemoteMissingURL:      "远端额度观测已启用，但缺少远端地址",
	model.ErrUpstreamAccountRemoteMissingUID:      "远端额度观测已启用，但缺少远端用户 ID",
	model.ErrUpstreamAccountRemoteMissingToken:    "远端额度观测已启用，但缺少远端 access token",
	model.ErrUpstreamAccountRemoteMissingEmail:    "远端额度观测已启用，但缺少远端邮箱",
	model.ErrUpstreamAccountRemoteMissingPassword: "远端额度观测已启用，但缺少远端密码",
	model.ErrUpstreamAccountRemoteTokenEmpty:      "远端 access token 为空",
	model.ErrUpstreamAccountRemoteNotNewAPI:       "远端不是受支持的 new-api 实例",
	model.ErrUpstreamAccountRemoteURLInvalid:      "远端额度地址不可用",
	model.ErrUpstreamAccountRemoteRequestFail:     "远端请求失败",
	model.ErrUpstreamAccountTypeUnsupported:       "当前仅支持 new-api、sub2api 和 OpenRouter 上游账户",
	model.ErrUpstreamAccountNameEmpty:             "上游账户名称不能为空",
	model.ErrUpstreamAccountInvalid:               "无效的上游账户",
	model.ErrUpstreamAccountTokenEmpty:            "上游 access token 不能为空",
	model.ErrUpstreamAccountEmailEmpty:            "sub2api 邮箱不能为空",
	model.ErrUpstreamAccountPasswordEmpty:         "sub2api 密码不能为空",
	model.ErrUpstreamAccountGroupTooLong:          "账户分组名称不能超过 64 个字符",
	model.ErrUpstreamAccountAlertThresholdInvalid: "余额警戒线必须为不小于 0 的有效数字",
	model.ErrUpstreamAccountDiscoveryHostInvalid:  "无效的上游站点地址或域名",
	model.ErrUpstreamAccountDiscoveryIgnoreLimit:  "已忽略站点数量已达上限",
	model.ErrUpstreamSiteAliasConflict:            "该地址已被占用，请检查已有监控或解除原关联",
	model.ErrUpstreamSiteAliasTarget:              "请选择已有监控的站点",
	model.ErrUpstreamSiteAliasLimit:               "站点别名数量已达上限",
}

func upstreamAccountApiError(c *gin.Context, err error) {
	for sentinel, message := range upstreamAccountErrorMap {
		if errors.Is(err, sentinel) {
			common.ApiErrorMsg(c, message)
			return
		}
	}
	common.ApiError(c, err)
}

func GetUpstreamAccounts(c *gin.Context) {
	accounts, err := model.GetUpstreamAccountOptions()
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, accounts)
}

func SaveUpstreamAccount(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	account := model.UpstreamAccount{}
	if err := common.Unmarshal(body, &account); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var providedFields map[string]any
	if err := common.Unmarshal(body, &providedFields); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	_, account.GroupNameProvided = providedFields["group_name"]
	_, account.BalanceAlertThresholdUSDProvided = providedFields["balance_alert_threshold_usd"]
	if rawID := strings.TrimSpace(c.Param("id")); rawID != "" {
		id, err := strconv.Atoi(rawID)
		if err != nil || id <= 0 {
			common.ApiErrorMsg(c, "无效的上游账户")
			return
		}
		account.Id = id
	}
	saved, err := model.SaveUpstreamAccount(account)
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, saved)
}

func GetUpstreamAccountSettings(c *gin.Context) {
	settings, err := model.GetUpstreamAccountSettings()
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, settings)
}

func UpdateUpstreamAccountSettings(c *gin.Context) {
	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var providedFields map[string]any
	if err := common.Unmarshal(body, &providedFields); err != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if _, ok := providedFields["default_balance_alert_threshold_usd"]; !ok {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	var request struct {
		DefaultBalanceAlertThresholdUSD *float64 `json:"default_balance_alert_threshold_usd"`
	}
	if err := common.Unmarshal(body, &request); err != nil || request.DefaultBalanceAlertThresholdUSD == nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	settings, err := model.SaveUpstreamAccountSettings(model.UpstreamAccountSettings{
		DefaultBalanceAlertThresholdUSD: *request.DefaultBalanceAlertThresholdUSD,
	})
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, settings)
}

func DeleteUpstreamAccount(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的上游账户")
		return
	}
	if err := model.DeleteUpstreamAccount(id); err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"deleted": true})
}

func SyncUpstreamAccount(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的上游账户")
		return
	}
	account, syncErr := model.SyncUpstreamAccount(id, true)
	if syncErr != nil {
		upstreamAccountApiError(c, syncErr)
		return
	}
	common.ApiSuccess(c, account)
}

func SyncAllUpstreamAccounts(c *gin.Context) {
	accounts, err := model.SyncAllUpstreamAccounts(true)
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, accounts)
}

func GetUpstreamAccountTrend(c *gin.Context) {
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的上游账户")
		return
	}
	startTimestamp, _ := strconv.ParseInt(strings.TrimSpace(c.Query("start_timestamp")), 10, 64)
	endTimestamp, _ := strconv.ParseInt(strings.TrimSpace(c.Query("end_timestamp")), 10, 64)
	customIntervalMinutes, _ := strconv.Atoi(strings.TrimSpace(c.Query("custom_interval_minutes")))
	trend, trendErr := model.GetUpstreamAccountTrend(
		id,
		startTimestamp,
		endTimestamp,
		c.DefaultQuery("granularity", "day"),
		customIntervalMinutes,
	)
	if trendErr != nil {
		upstreamAccountApiError(c, trendErr)
		return
	}
	common.ApiSuccess(c, trend)
}

func GetOpenRouterAccountFinance(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "无效的上游账户")
		return
	}
	data, err := model.GetOpenRouterAccountFinance(c.Request.Context(), id)
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, data)
}

func GetUnconfiguredUpstreamAccounts(c *gin.Context) {
	var ownerFilter *int
	if ownerID, scoped := channelReadScopeOwnerID(c); scoped {
		if ownerID <= 0 || !contextHasAdminPermission(c, constant.PermChannelReadOwn) {
			common.ApiSuccess(c, &model.UpstreamAccountDiscoveryResult{
				ChannelScope: "none",
				Items:        []model.UpstreamAccountDiscoveryCandidate{},
				Ignored:      []model.UpstreamAccountDiscoveryCandidate{},
			})
			return
		}
		ownerFilter = &ownerID
	}
	result, err := model.DiscoverUnconfiguredUpstreamAccounts(ownerFilter)
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, result)
}

func IgnoreUnconfiguredUpstreamHost(c *gin.Context) {
	setUpstreamDiscoveryIgnored(c, true)
}

func RestoreUnconfiguredUpstreamHost(c *gin.Context) {
	setUpstreamDiscoveryIgnored(c, false)
}

func setUpstreamDiscoveryIgnored(c *gin.Context, ignored bool) {
	// A host may span several owners. The route requires account management,
	// and only a global channel reader can change this shared list.
	if !canReadAllChannels(c) {
		rejectChannelScopeForbidden(c, "修改全站忽略名单需要查看全部渠道的权限")
		return
	}
	var req struct {
		Host string `json:"host"`
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil || common.Unmarshal(body, &req) != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	host, err := model.SetUpstreamDiscoveryIgnored(req.Host, ignored)
	if err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"host": host, "ignored": ignored})
}

func AddUpstreamSiteAlias(c *gin.Context) {
	setUpstreamSiteAlias(c, false)
}

func RemoveUpstreamSiteAlias(c *gin.Context) {
	setUpstreamSiteAlias(c, true)
}

func setUpstreamSiteAlias(c *gin.Context, remove bool) {
	if !canReadAllChannels(c) {
		rejectChannelScopeForbidden(c, "修改站点别名需要查看全部渠道的权限")
		return
	}
	var req struct {
		Host       string `json:"host"`
		TargetHost string `json:"target_host"`
	}
	body, err := io.ReadAll(c.Request.Body)
	if err != nil || common.Unmarshal(body, &req) != nil {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	if err := model.SetUpstreamSiteAlias(req.Host, req.TargetHost, remove); err != nil {
		upstreamAccountApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
