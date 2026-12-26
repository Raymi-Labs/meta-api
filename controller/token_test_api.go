package controller

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

type tokenTestRequest struct {
	Model string `json:"model"`
	Group string `json:"group"`
}

func GetTokenModels(c *gin.Context) {
	userId := c.GetInt("id")
	tokenID := strings.TrimSpace(c.Query("token_id"))
	requestedGroup := strings.TrimSpace(c.Query("group"))
	detail, _ := strconv.ParseBool(c.Query("detail"))
	fallback, _ := strconv.ParseBool(c.Query("auto_group_fallback"))

	var (
		models     []string
		token      *model.Token
		err        error
		testGroups []string
	)

	if tokenID != "" {
		id := common.String2Int(tokenID)
		if id <= 0 {
			common.ApiError(c, fmt.Errorf("token_id 无效"))
			return
		}
		var tokenErr error
		token, tokenErr = model.GetTokenByIds(id, userId)
		if tokenErr != nil {
			common.ApiError(c, tokenErr)
			return
		}
		testGroups, err = tokenCatalogGroups(userId, token)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		token, err = scopedTokenForTest(userId, token, requestedGroup)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		models, err = resolveTokenAllowedModels(userId, token)
	} else {
		payer, payerErr := parseTokenPayer(c.Query("payer"))
		if payerErr != nil {
			common.ApiError(c, payerErr)
			return
		}
		if payer == model.TokenPayerEnterprise {
			// 企业付款的草稿：分组与模型目录按企业计费用户组和企业模型限制计算。
			token = &model.Token{UserId: userId, Group: requestedGroup, AutoGroupFallback: fallback}
			if err := enterprisePayerDraft(userId, token); err != nil {
				enterpriseApiError(c, err)
				return
			}
			if err := tokenRoutingDraft(c, token); err != nil {
				common.ApiError(c, err)
				return
			}
			models, err = resolveTokenAllowedModels(userId, token)
		} else if raw := c.Query("routing_config"); raw != "" {
			token = &model.Token{Group: requestedGroup, RoutingConfig: raw}
			if err := tokenRoutingDraft(c, token); err != nil {
				common.ApiError(c, err)
				return
			}
			models, err = resolveTokenAllowedModels(userId, token)
		} else {
			models, err = resolveRequestedTokenModels(userId, requestedGroup, fallback)
		}
	}
	if err != nil {
		common.ApiError(c, err)
		return
	}

	if detail {
		modelOptions, optionErr := buildTokenModelOptions(userId, token, requestedGroup, fallback)
		if optionErr != nil {
			common.ApiError(c, optionErr)
			return
		}
		fillTokenModelVendors(modelOptions)
		c.JSON(http.StatusOK, gin.H{
			"success": true,
			"message": "",
			"data":    modelOptions,
			"groups":  testGroups,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    models,
	})
}

func TestToken(c *gin.Context) {
	userId := c.GetInt("id")
	id := common.String2Int(c.Param("id"))
	if id <= 0 {
		common.ApiError(c, fmt.Errorf("id 无效"))
		return
	}

	token, err := model.GetTokenByIds(id, userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	if token.Status != common.TokenStatusEnabled {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌已被禁用或已耗尽，无法测试",
			"time":    0.0,
		})
		return
	}
	if token.EnterpriseId > 0 {
		// 控制台测试入口会按模型走到视频、任务等多种调用类型，企业额度尚未全部接入，先整体关闭。
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": model.ErrEnterpriseUnsupported.Error(),
			"time":    0.0,
		})
		return
	}
	if token.ExpiredTime != -1 && token.ExpiredTime <= common.GetTimestamp() {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "令牌已过期，无法测试",
			"time":    0.0,
		})
		return
	}

	req := tokenTestRequest{}
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiError(c, err)
		return
	}
	req.Model = strings.TrimSpace(req.Model)
	if req.Model == "" {
		common.ApiError(c, fmt.Errorf("model 不能为空"))
		return
	}
	userCache, err := model.GetUserCache(userId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// Check the exact requested model before producing a narrowed test token;
	// wildcard aliases in the catalog must not erase an exact model override.
	if requestedGroup := strings.TrimSpace(req.Group); requestedGroup != "" && requestedGroup != "*" && token.RoutingConfig != "" {
		groups, scopeErr := service.TokenConfiguredGroups(userCache.Group, token, req.Model)
		if scopeErr != nil || !common.StringsContains(groups, requestedGroup) {
			common.ApiError(c, fmt.Errorf("该模型不允许使用所选测试分组"))
			return
		}
	}
	token, err = scopedTokenForTest(userId, token, req.Group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !model.IsModelCallableByRole(req.Model, model.EffectiveModelPermissionRole(userId, userCache.Role)) {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "无权调用此模型",
			"time":    0.0,
		})
		return
	}
	isAllowed := false
	matchName := ratio_setting.FormatMatchingModelName(req.Model)
	models, err := resolveTokenAllowedModelsRaw(userId, token)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	for _, modelName := range models {
		if modelName == req.Model || ratio_setting.FormatMatchingModelName(modelName) == matchName {
			isAllowed = true
			break
		}
	}
	if !isAllowed {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "该令牌当前分组不可测试此模型",
			"time":    0.0,
		})
		return
	}
	consumedTime, message, runErr := runTokenRelayTest(c, token, req.Model, "")
	if value, exists := c.Get(videoPreflightKind); exists {
		c.JSON(http.StatusOK, videoPreflightResponse(value.(*videoPreflight)))
		return
	}
	if runErr != nil {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": message,
			"time":    consumedTime,
		})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"time":    consumedTime,
	})
}
