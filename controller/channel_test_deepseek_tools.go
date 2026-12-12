package controller

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/gin-gonic/gin"
)

// Only a confirmed, explicit administrator POST can run this probe. Never forward
// a caller-supplied URL, query, model mapping, stream flag or endpoint override.
func testDeepSeekChannelTool(c *gin.Context, channel *model.Channel, name string) {
	start := time.Now()
	finish := func(ok bool, status int, message string) {
		c.JSON(http.StatusOK, gin.H{
			"success":     ok,
			"status_code": status,
			"message":     message,
			"test_kind":   "deepseek_tool",
			"time":        time.Since(start).Seconds(),
		})
	}
	path := common.DeepSeekToolPath(name)
	if path == "" || channel.Type != constant.ChannelTypeDeepSeek ||
		!slices.ContainsFunc(channel.GetModels(), func(s string) bool { return strings.TrimSpace(s) == name }) ||
		common.DeepSeekToolModel(constant.DeepSeekSearchPath) == common.DeepSeekToolModel(constant.DeepSeekFetchPath) {
		finish(false, http.StatusBadRequest, "请检查 DeepSeek 渠道和网页工具模型配置。")
		return
	}
	payload := []byte(`{"query":"DeepSeek","count":1}`)
	if path == constant.DeepSeekFetchPath {
		payload = []byte(`{"url":"https://api-docs.deepseek.com/"}`)
	}
	probe, _ := createInternalJSONContext(c, http.MethodPost, path, payload, "application/json")
	defer common.CleanupBodyStorage(probe)
	ctx, cancel := context.WithTimeout(c.Request.Context(), 30*time.Second)
	defer cancel()
	probe.Request = probe.Request.WithContext(ctx)
	if err := middleware.SetupContextForSelectedChannel(probe, channel, name); err != nil {
		finish(false, err.StatusCode, "当前渠道没有可用的测试密钥。")
		return
	}
	info := relaycommon.GenRelayInfoDeepSeekTool(probe)
	if strings.TrimSpace(info.ApiKey) == "" {
		finish(false, http.StatusBadRequest, "当前渠道未配置密钥。")
		return
	}
	req, client, apiErr := prepareDeepSeekToolRequest(probe, info, payload)
	if apiErr != nil {
		finish(false, apiErr.StatusCode, "请检查渠道地址和代理配置。")
		return
	}
	resp, data, apiErr := sendDeepSeekToolRequest(probe, channel, info, req, client)
	if apiErr != nil {
		finish(false, apiErr.StatusCode, apiErr.Error())
		return
	}
	// A provider can echo credentials or arbitrary page content in the error.
	// Return the protocol status, never the body or its error strings.
	success, upstreamErr := deepSeekToolOutcome(path, resp.StatusCode, data)
	switch {
	case success:
		finish(true, http.StatusOK, "")
	case resp.StatusCode != http.StatusOK:
		finish(false, resp.StatusCode, fmt.Sprintf("%s: HTTP %d %s", path, resp.StatusCode, http.StatusText(resp.StatusCode)))
	case upstreamErr != nil:
		finish(false, http.StatusBadGateway, "网页工具返回了错误对象。")
	default:
		finish(false, http.StatusBadGateway, "网页工具未返回有效的搜索结果或网页正文。")
	}
}
