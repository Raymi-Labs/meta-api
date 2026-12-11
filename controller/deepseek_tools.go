package controller

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
)

func RelayDeepSeekTool(c *gin.Context) {
	path := c.Request.URL.Path
	info := relaycommon.GenRelayInfoDeepSeekTool(c)
	respondError := func(err *types.NewAPIError) {
		service.MarkRequestFailure(c, err)
		c.AbortWithStatusJSON(err.StatusCode, gin.H{"error": err.ToOpenAIError()})
	}
	if info.ChannelType != constant.ChannelTypeDeepSeek {
		respondError(types.NewErrorWithStatusCode(errors.New("DeepSeek web tools require a DeepSeek channel"), "deepseek_tool_channel_required", http.StatusBadRequest))
		return
	}

	body, err := common.GetBodyStorage(c)
	if err != nil {
		status := http.StatusBadRequest
		if common.IsRequestBodyTooLargeError(err) {
			status = http.StatusRequestEntityTooLarge
		}
		respondError(types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, status))
		return
	}
	payload, err := body.Bytes()
	if err != nil {
		respondError(types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest))
		return
	}

	base := info.ChannelBaseUrl
	if base == "" {
		base = constant.ChannelBaseURLs[constant.ChannelTypeDeepSeek]
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, strings.TrimRight(base, "/")+path, bytes.NewReader(payload))
	if err != nil {
		respondError(types.NewErrorWithStatusCode(errors.New("invalid DeepSeek channel base URL"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway))
		return
	}
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)
	req.Header.Set("Content-Type", c.GetHeader("Content-Type"))
	client, err := service.NewProxyHttpClient(info.ChannelSetting.Proxy)
	if err != nil {
		respondError(types.NewErrorWithStatusCode(errors.New("invalid DeepSeek channel proxy"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway))
		return
	}
	// Keep the original status and prevent a redirect from submitting another request.
	upstream := *client
	upstream.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	price, err := helper.ModelPriceHelperPerCall(c, info)
	if err != nil {
		respondError(types.NewErrorWithStatusCode(err, types.ErrorCodeModelPriceError, http.StatusBadRequest))
		return
	}
	if !price.FreeModel || info.EnterpriseId > 0 {
		if apiErr := service.PreConsumeBilling(c, price.Quota, info); apiErr != nil {
			respondError(apiErr)
			return
		}
		defer info.Billing.Refund(c)
	}

	resp, err := upstream.Do(req)
	if err != nil {
		respondError(types.NewErrorWithStatusCode(errors.New("DeepSeek web tool request failed"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway))
		return
	}
	defer resp.Body.Close()
	info.SetFirstResponseTime()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		respondError(types.NewErrorWithStatusCode(errors.New("unable to read DeepSeek web tool response"), types.ErrorCodeBadResponseBody, http.StatusBadGateway))
		return
	}

	success := resp.StatusCode == http.StatusOK && deepSeekToolHasResult(path, data)
	c.Set(service.RequestOutcomeKey, success)
	if success {
		if info.Billing != nil {
			if err := service.SettleBilling(c, info, price.Quota); err != nil {
				logger.LogError(c, "DeepSeek web tool billing settlement failed: "+err.Error())
				respondError(types.NewErrorWithStatusCode(errors.New("web tool billing settlement failed"), types.ErrorCodeModelPriceError, http.StatusInternalServerError))
				return
			}
		}
		recordDeepSeekToolConsumption(c, info, path, price)
	} else if resp.StatusCode >= http.StatusBadRequest {
		err := fmt.Errorf("DeepSeek web tool returned HTTP %d", resp.StatusCode)
		service.MarkRequestFailure(c, types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponseStatusCode, resp.StatusCode))
	}
	if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
		c.Header("Retry-After", retryAfter)
	}
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), data)
}

func deepSeekToolHasResult(path string, data []byte) bool {
	if path == constant.DeepSeekSearchPath {
		var result struct {
			Results []json.RawMessage `json:"results"`
		}
		return common.Unmarshal(data, &result) == nil && len(result.Results) > 0
	}
	var result struct {
		Content string `json:"content"`
	}
	return common.Unmarshal(data, &result) == nil && strings.TrimSpace(result.Content) != ""
}

func recordDeepSeekToolConsumption(c *gin.Context, info *relaycommon.RelayInfo, path string, price types.PriceData) {
	tool := strings.TrimPrefix(path, "/v1/tools/")
	ratio := price.GroupRatioInfo
	other := service.GenerateTextOtherInfo(c, info, 0, ratio.GroupRatio, 0, 0, 0, price.ModelPrice, ratio.GroupSpecialRatio)
	other["deepseek_tool"] = tool
	content := "DeepSeek " + tool + "，按次计费"
	if timeRatio := service.FormatTimeRatioContent(price); timeRatio != "" {
		content += "，" + timeRatio
	}
	service.RecordRelayUsageStats(info, price.Quota)
	model.RecordConsumeLog(c, info.UserId, model.RecordConsumeLogParams{
		ChannelId:      info.ChannelId,
		ModelName:      info.OriginModelName,
		TokenName:      c.GetString("token_name"),
		Quota:          price.Quota,
		Content:        content,
		TokenId:        info.TokenId,
		Group:          info.UsingGroup,
		UseTimeSeconds: int(time.Since(info.StartTime).Seconds()),
		Other:          other,
	})
}
