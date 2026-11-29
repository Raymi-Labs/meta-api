package minimax

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestGetRequestURLForImageGeneration(t *testing.T) {
	t.Parallel()

	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelBaseUrl: "https://api.minimax.chat",
		},
	}

	got, err := GetRequestURL(info)
	if err != nil {
		t.Fatalf("GetRequestURL returned error: %v", err)
	}

	want := "https://api.minimax.chat/v1/image_generation"
	if got != want {
		t.Fatalf("GetRequestURL() = %q, want %q", got, want)
	}
}

func TestConvertImageRequest(t *testing.T) {
	t.Parallel()

	adaptor := &Adaptor{}
	info := &relaycommon.RelayInfo{
		RelayMode:       relayconstant.RelayModeImagesGenerations,
		OriginModelName: "image-01",
	}
	request := dto.ImageRequest{
		Model:          "image-01",
		Prompt:         "a red fox in snowfall",
		Size:           "1536x1024",
		ResponseFormat: "url",
		N:              common.GetPointer(uint(2)),
	}

	got, err := adaptor.ConvertImageRequest(gin.CreateTestContextOnly(httptest.NewRecorder(), gin.New()), info, request)
	if err != nil {
		t.Fatalf("ConvertImageRequest returned error: %v", err)
	}

	body, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("json.Marshal returned error: %v", err)
	}

	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("json.Unmarshal returned error: %v", err)
	}

	if payload["model"] != "image-01" {
		t.Fatalf("model = %#v, want %q", payload["model"], "image-01")
	}
	if payload["prompt"] != request.Prompt {
		t.Fatalf("prompt = %#v, want %q", payload["prompt"], request.Prompt)
	}
	if payload["n"] != float64(2) {
		t.Fatalf("n = %#v, want 2", payload["n"])
	}
	if payload["aspect_ratio"] != "3:2" {
		t.Fatalf("aspect_ratio = %#v, want %q", payload["aspect_ratio"], "3:2")
	}
	if payload["response_format"] != "url" {
		t.Fatalf("response_format = %#v, want %q", payload["response_format"], "url")
	}
}

func TestDoResponseForImageGeneration(t *testing.T) {
	t.Parallel()

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)

	info := &relaycommon.RelayInfo{
		RelayMode: relayconstant.RelayModeImagesGenerations,
		StartTime: time.Unix(1700000000, 0),
	}
	resp := &http.Response{
		StatusCode: http.StatusOK,
		Header:     make(http.Header),
		Body:       ioNopCloser(`{"data":{"image_urls":["https://example.com/minimax.png"]}}`),
	}

	adaptor := &Adaptor{}
	usage, err := adaptor.DoResponse(c, resp, info)
	if err != nil {
		t.Fatalf("DoResponse returned error: %v", err)
	}
	if usage == nil {
		t.Fatalf("DoResponse returned nil usage")
	}

	body := recorder.Body.String()
	if !strings.Contains(body, `"url":"https://example.com/minimax.png"`) {
		t.Fatalf("response body = %s, want OpenAI image response with image URL", body)
	}
	if strings.Contains(body, `"image_urls"`) {
		t.Fatalf("response body = %s, should not expose raw MiniMax image_urls payload", body)
	}
}

type nopReadCloser struct {
	*strings.Reader
}

func (n nopReadCloser) Close() error {
	return nil
}

func ioNopCloser(body string) nopReadCloser {
	return nopReadCloser{Reader: strings.NewReader(body)}
}

func TestH3ImageUsageFeedsThreeTokenPrices(t *testing.T) {
	for _, tc := range []struct {
		model, expr       string
		imageIn, imageOut float64
	}{
		{"MiniMax-H3-Image", `tier("standard", p * 75 + img * 50 + img_o * 125)`, 50, 125},
		{"MiniMax-H3-Image-Highspeed", `tier("standard", p * 75 + img * 100 + img_o * 250)`, 100, 250},
	} {
		for _, mode := range []int{relayconstant.RelayModeImagesGenerations, relayconstant.RelayModeImagesEdits} {
			path := "/v1/images/generations"
			if mode == relayconstant.RelayModeImagesEdits {
				path = "/v1/images/edits"
			}
			info := &relaycommon.RelayInfo{OriginModelName: "local-alias", RelayFormat: types.RelayFormatOpenAIImage, RelayMode: mode, ChannelMeta: &relaycommon.ChannelMeta{ChannelBaseUrl: "https://api.minimax.cn", UpstreamModelName: tc.model}}
			url, err := GetRequestURL(info)
			require.NoError(t, err)
			require.Equal(t, "https://api.minimax.cn"+path, url)
			for _, stream := range []bool{false, true} {
				info.IsStream = stream
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", path, nil)
				c.Request.Header.Set("Content-Type", "application/json")
				a := &Adaptor{}
				req := dto.ImageRequest{Model: tc.model, Prompt: "test", Size: "auto"}
				got, err := a.ConvertImageRequest(c, info, req)
				require.NoError(t, err)
				require.IsType(t, req, got)
				raw := `{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"text_tokens":30,"image_tokens":70},"output_tokens_details":{"image_tokens":20},"total_tokens":120}`
				body, ct := `{"data":[{"url":"https://example.org/image.png"}],"usage":`+raw+`}`, "application/json"
				if stream {
					event := "image_generation"
					if mode == relayconstant.RelayModeImagesEdits {
						event = "image_edit"
					}
					body = "data: " + `{"type":"` + event + `.partial_failed","error":{"message":"one image failed"}}` + "\n\n" + "data: " + `{"type":"` + event + `.completed","usage":` + raw + `}` + "\n\ndata: [DONE]\n\n"
					ct = "text/event-stream"
				}
				resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {ct}}, Body: io.NopCloser(strings.NewReader(body))}
				result, apiErr := a.DoResponse(c, resp, info)
				require.Nil(t, apiErr)
				_, _, err = billingexpr.RunExpr(tc.expr, billingexpr.TokenParams{})
				require.NoError(t, err)
				params := service.BuildTieredTokenParams(result.(*dto.Usage), false, billingexpr.UsedVars(tc.expr))
				require.Equal(t, 30.0, params.P)
				require.Equal(t, 70.0, params.Img)
				require.Equal(t, 20.0, params.ImgO)
				require.Zero(t, params.C)
				cost, _, err := billingexpr.RunExpr(tc.expr, params)
				require.NoError(t, err)
				require.Equal(t, 30*75+70*tc.imageIn+20*tc.imageOut, cost)
			}
		}
	}
}
