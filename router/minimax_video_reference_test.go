package router

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/require"
)

func TestMiniMaxVideoReferenceUploadThroughTokenRouter(t *testing.T) {
	api := setupEnterpriseAPI(t, false)
	var picture bytes.Buffer
	require.NoError(t, png.Encode(&picture, image.NewGray(image.Rect(0, 0, 320, 320))))
	stored := make(chan []byte, 1)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v2/video_generation" {
			http.NotFound(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		select {
		case stored <- body:
		default:
			http.Error(w, "unexpected second submission", http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"task_id":"fixture-minimax-upstream"}`)
	})
	prices := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(prices)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"h3-upload-fixture":0.001}`))
	inputPrices := ratio_setting.H3VideoInputPricesJSON()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateH3VideoInputPrices(inputPrices)) })
	require.NoError(t, ratio_setting.UpdateH3VideoInputPrices(`{"MiniMax-H3":{"image_usd_per_image":0.002,"free_images_per_task":0}}`))
	const alias = "h3-upload-fixture"
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{"type": constant.ChannelTypeMiniMax, "models": alias, "model_mapping": `{"h3-upload-fixture":"MiniMax-H3"}`}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Model: alias, ChannelId: 1, Group: "default", Enabled: true}).Error)
	user := api.user("photo")
	require.NoError(t, model.DB.Model(user).Update("quota", 1000000).Error)
	token := api.token(user, "video", model.TokenPayerPersonal, nil)
	var formBody bytes.Buffer
	form := multipart.NewWriter(&formBody)
	for k, v := range map[string]string{"model": alias, "prompt": "pan left", "seconds": "5", "resolution": "768p", "aspect_ratio": "1:1", "size": "768x768"} {
		require.NoError(t, form.WriteField(k, v))
	}
	file, err := form.CreateFormFile("images", "not-forwarded.png")
	require.NoError(t, err)
	_, err = file.Write(picture.Bytes())
	require.NoError(t, err)
	require.NoError(t, form.Close())
	before := api.personalQuota(user)
	req := httptest.NewRequest(http.MethodPost, "/v1/videos", &formBody)
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer sk-"+token.Key)
	rec := httptest.NewRecorder()
	api.engine.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.EqualValues(t, 1, calls.Load())
	var public dto.OpenAIVideo
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &public))
	require.NotEmpty(t, public.ID)
	require.NotContains(t, rec.Body.String(), "fixture-minimax-upstream")
	want, err := common.Marshal(map[string]any{"model": "MiniMax-H3", "content": []any{map[string]any{"type": "text", "text": "pan left"}, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:image/png;base64," + base64.StdEncoding.EncodeToString(picture.Bytes())}, "role": "reference_image"}}, "resolution": "768P", "duration": 5, "ratio": "1:1"})
	require.NoError(t, err)
	require.JSONEq(t, string(want), string(<-stored))
	var task model.Task
	require.NoError(t, model.DB.Where("task_id = ? AND user_id = ?", public.ID, user.Id).First(&task).Error)
	require.Equal(t, "MiniMax-H3", task.Properties.UpstreamModelName)
	require.Equal(t, int(0.003*common.QuotaPerUnit), task.Quota)
	quota := api.personalQuota(user)
	require.Equal(t, before-task.Quota, quota)
	broken := append([]byte(nil), picture.Bytes()...)
	broken[len(broken)-6] ^= 0xff // valid PNG signature, corrupt final chunk
	// Send the same form with damaged image bytes. Validation must precede the paid POST.
	var invalid bytes.Buffer
	badForm := multipart.NewWriter(&invalid)
	for k, v := range map[string]string{"model": alias, "prompt": "pan left", "seconds": "5", "resolution": "768P", "aspect_ratio": "1:1"} {
		require.NoError(t, badForm.WriteField(k, v))
	}
	f, err := badForm.CreateFormFile("images", "private-fixture.png")
	require.NoError(t, err)
	_, err = f.Write(broken)
	require.NoError(t, err)
	require.NoError(t, badForm.Close())
	r := httptest.NewRequest(http.MethodPost, "/v1/video/generations", &invalid)
	r.Header.Set("Content-Type", badForm.FormDataContentType())
	r.Header.Set("Authorization", "Bearer sk-"+token.Key)
	w := httptest.NewRecorder()
	api.engine.ServeHTTP(w, r)
	require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
	require.NotContains(t, w.Body.String(), "private-fixture")
	bad := api.relayCall(token, http.MethodPost, "/v1/video/generations", `{"model":"h3-upload-fixture","prompt":"pan left","duration":5,"resolution":"768P","ratio":"1:1","input_reference":"data:image/png;base64,%%%"}`)
	require.Equal(t, http.StatusBadRequest, bad.Code, bad.Body.String())
	require.EqualValues(t, 1, calls.Load())
	require.Equal(t, quota, api.personalQuota(user))
}
