package hailuo

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestV1ReferenceReachesFirstFrame(t *testing.T) {
	service.InitHttpClient()
	const photo = "https://example.test/ref.png"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/v1/video_generation", r.URL.Path)
		require.Equal(t, http.MethodPost, r.Method)
		var wire VideoRequest
		require.NoError(t, common.DecodeJson(r.Body, &wire))
		require.Equal(t, photo, wire.FirstFrameImage)
		require.Equal(t, "MiniMax-Hailuo-2.3", wire.Model)
		_, _ = io.WriteString(w, `{"task_id":"v1-fixture","base_resp":{"status_code":0}}`)
	}))
	t.Cleanup(srv.Close)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/videos", strings.NewReader(`{"model":"MiniMax-Hailuo-2.3","prompt":"follow the subject","input_reference":"https://example.test/ref.png"}`))
	c.Request.Header.Set("Content-Type", "application/json")
	t.Cleanup(func() { common.CleanupBodyStorage(c) })
	info := &relaycommon.RelayInfo{OriginModelName: "MiniMax-Hailuo-2.3", ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "MiniMax-Hailuo-2.3", ChannelBaseUrl: srv.URL}, TaskRelayInfo: &relaycommon.TaskRelayInfo{}}
	a := &TaskAdaptor{}
	a.Init(info)
	require.Nil(t, a.ValidateRequestAndSetAction(c, info))
	require.NoError(t, a.PrepareTaskRequest(c, info))
	body, err := a.BuildRequestBody(c, info)
	require.NoError(t, err)
	resp, err := a.DoRequest(c, info, body)
	require.NoError(t, err)
	id, _, taskErr := a.DoResponse(c, resp, info)
	require.Nil(t, taskErr)
	require.Equal(t, "v1-fixture", id)
}

func TestH3AcceptsConsistentClientPixelSize(t *testing.T) {
	for _, tc := range []struct {
		resolution, size, ratio string
		valid                   bool
	}{
		{"768p", "768x768", "1:1", true}, {"480p", "854x480", "16:9", true}, {"768p", "768x1024", "3:4", true},
		{"768p", "1280x720", "16:9", false}, {"480p", "854x480", "9:16", false}, {"480p", "888x480", "16:9", false}, {"2K", "768x768", "1:1", false},
	} {
		model := "MiniMax-H3-Lite"
		if tc.resolution == "2K" {
			model = "MiniMax-H3"
		}
		raw := map[string]any{"prompt": "move", "seconds": "5", "resolution": tc.resolution, "size": tc.size, "aspect_ratio": tc.ratio, "images": []any{"https://example.test/a.png"}}
		p, err := normalizeH3(raw, model)
		if !tc.valid {
			require.Error(t, err)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, strings.ToUpper(tc.resolution), p.Resolution)
		require.Equal(t, tc.ratio, p.Ratio)
	}
}

func TestV1PhotoModelAndFieldBoundaries(t *testing.T) {
	const a = "https://example.test/a.png"
	const b = "https://example.test/b.png"
	nativeSubject := []any{map[string]any{"type": "character", "image": []any{a}}}
	for _, tc := range []struct {
		name, model          string
		fields               map[string]any
		first, last, subject string
	}{
		{name: "legacy fast", model: "MiniMax-Hailuo-2.3-Fast", fields: map[string]any{"image": a}, first: a},
		{name: "legacy native", model: "I2V-01", fields: map[string]any{"first_frame_image": a}, first: a},
		{name: "unified ordered pair", model: "MiniMax-Hailuo-02", fields: map[string]any{"images": []any{a, b}}, first: a, last: b},
		{name: "native metadata frames", model: "MiniMax-Hailuo-02", fields: map[string]any{"metadata": map[string]any{"first_frame_image": a, "last_frame_image": b}}, first: a, last: b},
		{name: "native last", model: "MiniMax-Hailuo-02", fields: map[string]any{"last_frame_image": b}, last: b},
		{name: "unified character", model: "S2V-01", fields: map[string]any{"input_reference": a}, subject: a},
		{name: "native character", model: "S2V-01", fields: map[string]any{"subject_reference": nativeSubject}, subject: a},
		{name: "conflicting metadata", model: "MiniMax-Hailuo-2.3", fields: map[string]any{"input_reference": a, "metadata": map[string]any{"FIRST_FRAME_IMAGE": b}}},
		{name: "invalid metadata reference", model: "MiniMax-Hailuo-2.3", fields: map[string]any{"metadata": "not-json"}},
		{name: "native subject conflict", model: "S2V-01", fields: map[string]any{"subject_reference": nativeSubject, "first_frame_image": a}},
		{name: "two unsupported", model: "MiniMax-Hailuo-2.3", fields: map[string]any{"images": []any{a, b}}},
		{name: "text only model", model: "T2V-01", fields: map[string]any{"image": a}},
		{name: "unknown model", model: "hailuo-next", fields: map[string]any{"input_reference": a}},
		{name: "wrong 02 frame resolution", model: "MiniMax-Hailuo-02", fields: map[string]any{"images": []any{a, b}, "resolution": "512P"}},
		{name: "legacy I2V 720P only", model: "I2V-01", fields: map[string]any{"input_reference": a, "resolution": "1080P"}},
		{name: "incompatible output length", model: "MiniMax-Hailuo-2.3", fields: map[string]any{"input_reference": a, "seconds": "10", "resolution": "1080P"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			tc.fields["prompt"] = "move"
			info := &relaycommon.RelayInfo{TaskRelayInfo: &relaycommon.TaskRelayInfo{}, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: tc.model}}
			p, err := (&TaskAdaptor{}).v1Request(c, info, tc.fields)
			if tc.first == "" && tc.last == "" && tc.subject == "" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.first, p.FirstFrameImage)
			require.Equal(t, tc.last, p.LastFrameImage)
			if tc.subject != "" {
				require.Equal(t, []SubjectReference{{Type: "character", Image: []string{tc.subject}}}, p.SubjectReference)
			} else {
				require.Empty(t, p.SubjectReference)
			}
		})
	}
}

func TestMiniMaxPhotoUploadFailures(t *testing.T) {
	for _, tc := range []struct {
		name, key, value string
		duplicate        bool
	}{
		{"wrong file type", "input_reference", "not an image", false},
		{"unknown file field", "attachment", "private fixture", false},
		{"file and form value", "input_reference", "private fixture", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body bytes.Buffer
			form := multipart.NewWriter(&body)
			require.NoError(t, form.WriteField("prompt", "test"))
			if tc.duplicate {
				require.NoError(t, form.WriteField(tc.key, "https://example.test/other"))
			}
			f, err := form.CreateFormFile(tc.key, "private-fixture-name.png")
			require.NoError(t, err)
			_, err = io.WriteString(f, tc.value)
			require.NoError(t, err)
			require.NoError(t, form.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest("POST", "/v1/videos", &body)
			c.Request.Header.Set("Content-Type", form.FormDataContentType())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			_, err = (&TaskAdaptor{}).requestFields(c)
			require.Error(t, err)
			require.NotContains(t, err.Error(), "private")
		})
	}
}

func TestMiniMaxInlinePhotoDimensions(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		h3, v1        bool
	}{
		{255, 255, false, false}, {256, 256, true, false}, {300, 300, true, false}, {301, 301, true, true}, {800, 320, true, true}, {802, 320, false, false},
	} {
		var b bytes.Buffer
		require.NoError(t, png.Encode(&b, image.NewGray(image.Rect(0, 0, tc.width, tc.height))))
		photo := "data:image/png;base64," + base64.StdEncoding.EncodeToString(b.Bytes())
		for h3, want := range map[bool]bool{true: tc.h3, false: tc.v1} {
			budget := int64(maxMiniMaxBodyBytes)
			err := validateMiniMaxPhoto(photo, h3, &budget)
			require.Equal(t, want, err == nil, "h3=%v, %dx%d", h3, tc.width, tc.height)
		}
	}
}

func TestH3UploadedPhotoRolesAndNineImagePricing(t *testing.T) {
	saved := ratio_setting.H3VideoInputPricesJSON()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateH3VideoInputPrices(saved)) })
	require.NoError(t, ratio_setting.UpdateH3VideoInputPrices(`{"MiniMax-H3":{"image_usd_per_image":0.125,"free_images_per_task":5}}`))
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 320, 320))))
	for _, tc := range []struct {
		field       string
		n           int
		role, ratio string
		cost        float64
	}{{"input_reference", 1, "first_frame", "adaptive", 0}, {"image", 1, "first_frame", "adaptive", 0}, {"images", 1, "reference_image", "1:1", 0}, {"images", 9, "reference_image", "1:1", 0.5}, {"images", 10, "", "", 0}} {
		t.Run(tc.field+strconv.Itoa(tc.n), func(t *testing.T) {
			var b bytes.Buffer
			form := multipart.NewWriter(&b)
			for k, v := range map[string]string{"prompt": "move", "seconds": "5", "resolution": "768P", "ratio": "1:1"} {
				require.NoError(t, form.WriteField(k, v))
			}
			for i := 0; i < tc.n; i++ {
				w, err := form.CreateFormFile(tc.field, "fixture.png")
				require.NoError(t, err)
				_, err = w.Write(picture.Bytes())
				require.NoError(t, err)
			}
			require.NoError(t, form.Close())
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/videos", &b)
			c.Request.Header.Set("Content-Type", form.FormDataContentType())
			t.Cleanup(func() { common.CleanupBodyStorage(c) })
			raw, err := (&TaskAdaptor{}).requestFields(c)
			if tc.n > 9 {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			p, err := normalizeH3(raw, "MiniMax-H3")
			require.NoError(t, err)
			require.Equal(t, tc.ratio, p.Ratio)
			require.Len(t, p.Content, tc.n+1)
			for _, item := range p.Content[1:] {
				require.Equal(t, tc.role, item.Role)
			}
			price, err := referencePrice(p)
			require.NoError(t, err)
			require.Equal(t, tc.cost, price.ImageUSD)
		})
	}
}
