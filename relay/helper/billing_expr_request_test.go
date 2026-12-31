package helper

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestResolveIncomingBillingExprRequestInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	ctx.Request.Header.Set("Content-Type", "application/json")

	body := []byte(`{"service_tier":"fast"}`)
	ctx.Request.Body = io.NopCloser(bytes.NewReader(body))
	ctx.Set(common.KeyRequestBody, body)

	info := &relaycommon.RelayInfo{
		RequestHeaders: map[string]string{"Content-Type": "application/json"},
	}

	input, err := ResolveIncomingBillingExprRequestInput(ctx, info)
	require.NoError(t, err)
	require.Equal(t, body, input.Body)
	require.Equal(t, "application/json", input.Headers["Content-Type"])
}

func TestResolveIncomingBillingExprRequestInputWithNilBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/channel/test/1", nil)
	ctx.Request.Body = nil
	ctx.Request.Header.Set("Content-Type", "application/json")

	input, err := ResolveIncomingBillingExprRequestInput(ctx, &relaycommon.RelayInfo{})
	require.NoError(t, err)
	require.Empty(t, input.Body)
}

func TestBuildBillingExprRequestInputFromRequest(t *testing.T) {
	request := &dto.GeneralOpenAIRequest{
		Model:  "gemini-3.1-pro-preview",
		Stream: true,
		Messages: []dto.Message{
			{
				Role:    "user",
				Content: "hi",
			},
		},
		MaxTokens: uint(3000),
	}

	input, err := BuildBillingExprRequestInputFromRequest(request, map[string]string{
		"Content-Type": "application/json",
		"X-Test":       "1",
	})
	require.NoError(t, err)
	require.Equal(t, "application/json", input.Headers["Content-Type"])
	require.Equal(t, "1", input.Headers["X-Test"])
	require.True(t, gjson.GetBytes(input.Body, "stream").Bool())
	require.Equal(t, "user", gjson.GetBytes(input.Body, "messages.0.role").String())
	require.Equal(t, float64(3000), gjson.GetBytes(input.Body, "max_tokens").Float())
}

func TestImageEditBillingInputUsesValidatedForm(t *testing.T) {
	var body bytes.Buffer
	m := multipart.NewWriter(&body)
	for k, v := range map[string]string{
		"model": "edit", "size": "1376x768", "quality": "high", "n": "2", "output_format": "png",
		"image": "data:image/png;base64,hidden", "prompt": "private", common.ImagePricingField: "forged",
	} {
		require.NoError(t, m.WriteField(k, v))
	}
	require.NoError(t, m.Close())
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/images/edits?size=ignored", &body)
	c.Request.Header.Set("Content-Type", m.FormDataContentType())
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	req, err := GetAndValidOpenAIImageRequest(c, relayconstant.RelayModeImagesEdits)
	require.NoError(t, err)
	require.Equal(t, "1376x768", req.Size)
	info := &relaycommon.RelayInfo{Request: req, RelayMode: relayconstant.RelayModeImagesEdits}
	input, err := ResolveIncomingBillingExprRequestInput(c, info)
	require.NoError(t, err)
	require.JSONEq(t, `{"size":"1376x768","quality":"high","n":2,"output_format":"png"}`, string(input.Body))
	info.BillingRequestInput = &input
	req.Size = "changed"
	again, err := ResolveIncomingBillingExprRequestInput(c, info)
	require.NoError(t, err)
	require.Equal(t, input.Body, again.Body)
}
