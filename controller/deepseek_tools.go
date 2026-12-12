package controller

import (
	"bytes"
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
	"github.com/tidwall/gjson"
)

const maxDeepSeekToolResponseBytes = 32 << 20

func RelayDeepSeekTool(c *gin.Context) {
	path := c.Request.URL.Path
	info := relaycommon.GenRelayInfoDeepSeekTool(c)
	respondError := func(err *types.NewAPIError) {
		service.MarkRequestFailure(c, err)
		c.AbortWithStatusJSON(err.StatusCode, gin.H{"error": err.ForClient(info.RequestId).ToOpenAIError()})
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

	req, upstream, apiErr := prepareDeepSeekToolRequest(c, info, payload)
	if apiErr != nil {
		respondError(apiErr)
		return
	}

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

	// Distribute has selected the channel, group and key. Admission must not rotate
	// that key or replay an upstream call after a rejection.
	channel, err := model.CacheGetChannel(info.ChannelId)
	if err != nil || channel == nil || channel.Type != constant.ChannelTypeDeepSeek {
		respondError(types.NewErrorWithStatusCode(errors.New("selected DeepSeek channel unavailable"), types.ErrorCodeGetChannelFailed, http.StatusServiceUnavailable))
		return
	}
	resp, data, apiErr := sendDeepSeekToolRequest(c, channel, info, req, upstream)
	if apiErr != nil {
		respondError(apiErr)
		return
	}
	if retryAfter := resp.Header.Get("Retry-After"); retryAfter != "" {
		c.Header("Retry-After", retryAfter)
	}
	success, upstreamErr := deepSeekToolOutcome(path, resp.StatusCode, data)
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
	} else if upstreamErr != nil {
		if upstreamErr.PrivateAvailabilityMessage() != "" {
			respondError(upstreamErr)
			return
		}
		service.MarkRequestFailure(c, upstreamErr)
	}
	c.Data(resp.StatusCode, resp.Header.Get("Content-Type"), data)
}

// Admin probes share the exact wire protocol, not the relay's customer billing session.
func prepareDeepSeekToolRequest(c *gin.Context, info *relaycommon.RelayInfo, payload []byte) (*http.Request, *http.Client, *types.NewAPIError) {
	path := c.Request.URL.Path
	base := info.ChannelBaseUrl
	if base == "" {
		base = constant.ChannelBaseURLs[constant.ChannelTypeDeepSeek]
	}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodPost, strings.TrimSuffix(strings.TrimRight(base, "/"), "/v1")+path, bytes.NewReader(payload))
	if err != nil {
		return nil, nil, types.NewErrorWithStatusCode(errors.New("invalid DeepSeek channel base URL"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	req.Header.Set("Authorization", "Bearer "+info.ApiKey)
	req.Header.Set("Content-Type", c.GetHeader("Content-Type"))
	client, err := service.NewProxyHttpClient(info.ChannelSetting.Proxy)
	if err != nil {
		return nil, nil, types.NewErrorWithStatusCode(errors.New("invalid DeepSeek channel proxy"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	// Keep the original status and prevent a redirect from submitting another request.
	upstream := *client
	upstream.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

	return req, &upstream, nil
}

// The caller owns the buffered result only; capacity covers the entire upstream read.
func sendDeepSeekToolRequest(c *gin.Context, channel *model.Channel, info *relaycommon.RelayInfo, req *http.Request, upstream *http.Client) (*http.Response, []byte, *types.NewAPIError) {
	release, capacityErr := acquireFixedChannelCapacityWithWait(c, channel)
	if capacityErr != nil {
		return nil, nil, capacityErr
	}
	if release != nil {
		defer release()
	}
	resp, err := upstream.Do(req)
	if err != nil {
		return nil, nil, types.NewErrorWithStatusCode(errors.New("DeepSeek web tool request failed"), types.ErrorCodeDoRequestFailed, http.StatusBadGateway)
	}
	defer resp.Body.Close()
	info.SetFirstResponseTime()
	data, err := readDeepSeekToolResponse(resp, maxDeepSeekToolResponseBytes)
	if err != nil {
		return nil, nil, types.NewErrorWithStatusCode(err, types.ErrorCodeBadResponseBody, http.StatusBadGateway)
	}

	return resp, data, nil
}

func readDeepSeekToolResponse(resp *http.Response, limit int64) ([]byte, error) {
	tooLarge := errors.New("DeepSeek web tool response exceeds size limit")
	if resp.ContentLength > limit {
		return nil, tooLarge
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, errors.New("unable to read DeepSeek web tool response")
	}
	if int64(len(data)) > limit {
		return nil, tooLarge
	}
	return data, nil
}

// Only inspect protocol fields: never classify search results or fetched page text as errors.
func deepSeekToolOutcome(path string, status int, data []byte) (bool, *types.NewAPIError) {
	var root gjson.Result
	if gjson.ValidBytes(data) {
		root = gjson.ParseBytes(data)
	}
	detail := root.Get("error")
	if status >= http.StatusBadRequest || (status == http.StatusOK && detail.Exists() && detail.Type != gjson.Null) {
		var provider types.OpenAIError
		if detail.IsObject() {
			_ = common.UnmarshalJsonStr(detail.Raw, &provider)
		} else if detail.Type == gjson.String {
			provider.Message = detail.Str
		}
		if provider.Message == "" {
			provider.Message = root.Get("message").String()
		}
		if provider.Message == "" {
			provider.Message = fmt.Sprintf("DeepSeek web tool returned HTTP %d", status)
		}
		err := types.WithOpenAIError(provider, status)
		err.UpstreamStatusCode = status
		return false, err
	}
	if status != http.StatusOK {
		return false, nil
	}
	if path == constant.DeepSeekSearchPath {
		results := root.Get("results")
		found := false
		if results.IsArray() {
			results.ForEach(func(_, item gjson.Result) bool {
				// An actual search hit has a URL or title. A null/empty placeholder is not billable.
				for _, field := range []string{"url", "title"} {
					if v := item.Get(field); v.Type == gjson.String && strings.TrimSpace(v.Str) != "" {
						found = true
						return false
					}
				}
				return true
			})
		}
		return found, nil
	}
	content := root.Get("content")
	return path == constant.DeepSeekFetchPath && content.Type == gjson.String && strings.TrimSpace(content.Str) != "", nil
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
