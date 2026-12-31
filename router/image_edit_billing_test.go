package router

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestImageEditTieredBilling(t *testing.T) {
	const name = "nano-banana-3"
	// Keep the preview branch: a missing multipart body only fails when the
	// outbound quantity is added to the frozen input before sending.
	const expr = `param("size") == nil && param("n") == nil ? tier("preview", 4000000) :
 param("size") == "1376x768" ? tier("image_1K", 4000000 * (param("n") ?? 1)) :
 param("size") == "2752x1536" ? tier("image_2K", 7000000 * (param("n") ?? 1)) : tier("unsupported_size", -1)`
	saved := billing_setting.TieredBundle{BillingMode: billing_setting.GetBillingModeCopy(), BillingExpr: billing_setting.GetBillingExprCopy()}
	t.Cleanup(func() { billing_setting.ReplaceBundle(saved) })
	billing_setting.ReplaceBundle(billing_setting.TieredBundle{
		BillingMode: map[string]string{name: billing_setting.BillingModeTieredExpr},
		BillingExpr: map[string]string{name: expr},
	})
	api := setupEnterpriseAPI(t, false)
	require.NoError(t, model.DB.AutoMigrate(&model.PulseWalletReservation{}, &model.PulseFundingLedger{}))
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/v1/images/edits", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Content-Type") == "application/json" {
			data, err := io.ReadAll(r.Body)
			assert.NoError(t, err)
			assert.Equal(t, "1376x768", gjson.GetBytes(data, "size").String())
			assert.JSONEq(t, `["data:image/png;base64,YQ==","data:image/png;base64,Yg=="]`, gjson.GetBytes(data, "image").Raw)
			io.WriteString(w, `{"created":100,"data":[{"b64_json":"bW9jaw=="}]}`)
			return
		}
		if !assert.NoError(t, r.ParseMultipartForm(1<<20)) {
			return
		}
		assert.Equal(t, name, r.PostForm.Get("model"))
		assert.Equal(t, "high", r.PostForm.Get("quality"))
		assert.Equal(t, "png", r.PostForm.Get("output_format"))
		assert.Contains(t, []string{"1", "2"}, r.PostForm.Get("n"))
		assert.Contains(t, []string{"1376x768", "2752x1536"}, r.PostForm.Get("size"))
		files := r.MultipartForm.File["image[]"]
		assert.Len(t, files, 2)
		for _, f := range files {
			file, err := f.Open()
			if !assert.NoError(t, err) {
				return
			}
			data, err := io.ReadAll(file)
			file.Close()
			assert.NoError(t, err)
			assert.Equal(t, f.Filename, string(data))
		}
		io.WriteString(w, `{"created":100,"data":[{"url":"https://example.invalid/mock.png"}]}`)
	})
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Update("models", name).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: name, ChannelId: 1, Enabled: true}).Error)
	u := api.user("mock-editor")
	require.NoError(t, model.DB.Model(u).Update("quota", 20000000).Error)
	token := api.token(u, "edit", model.TokenPayerPersonal, map[string]any{"unlimited_quota": false, "remain_quota": 20000000})
	t.Run("json_references", func(t *testing.T) {
		before := api.personalQuota(u)
		w := api.relayCall(token, http.MethodPost, "/v1/images/edits", `{
            "model":"nano-banana-3","prompt":"combine references","size":"1376x768","n":1,
            "image":["data:image/png;base64,YQ==","data:image/png;base64,Yg=="]}`)
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
		require.Contains(t, w.Body.String(), "bW9jaw==")
		require.Equal(t, 4*int(common.QuotaPerUnit), before-api.personalQuota(u))
	})
	for _, tc := range []struct {
		size, n, tier string
		units         int
	}{
		{"1376x768", "1", "image_1K", 4},
		{"2752x1536", "", "image_2K", 7},
		{"2752x1536", "2", "image_2K", 7}, // only one image returned
		{"unknown", "1", "", 0},
		{"", "1", "", 0},
	} {
		t.Run("multipart_"+tc.size+"_n"+tc.n, func(t *testing.T) {
			var body bytes.Buffer
			m := multipart.NewWriter(&body)
			for k, v := range map[string]string{
				"model": name, "prompt": "combine references", "size": tc.size,
				"quality": "high", "n": tc.n, "output_format": "png",
			} {
				if v != "" {
					require.NoError(t, m.WriteField(k, v))
				}
			}
			for _, file := range []string{"a.png", "b.png"} {
				p, err := m.CreateFormFile("image[]", file)
				require.NoError(t, err)
				_, err = io.WriteString(p, file)
				require.NoError(t, err)
			}
			require.NoError(t, m.Close())
			req := httptest.NewRequest(http.MethodPost, "/v1/images/edits", &body)
			req.Header.Set("Content-Type", m.FormDataContentType())
			req.Header.Set("Authorization", "Bearer sk-"+token.Key)
			before, prev := api.personalQuota(u), calls.Load()
			w := httptest.NewRecorder()
			api.engine.ServeHTTP(w, req)
			if tc.units == 0 {
				require.Equal(t, http.StatusBadRequest, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), "size is missing or unsupported")
				require.Equal(t, prev, calls.Load())
			} else {
				require.Equal(t, http.StatusOK, w.Code, w.Body.String())
				require.Contains(t, w.Body.String(), "mock.png")
				require.Equal(t, prev+1, calls.Load())
			}
			want := tc.units * int(common.QuotaPerUnit)
			require.Equal(t, want, before-api.personalQuota(u))
			var fresh model.Token
			require.NoError(t, model.DB.First(&fresh, token.Id).Error)
			require.Equal(t, api.personalQuota(u), fresh.RemainQuota)
			var logs []model.Log
			require.NoError(t, model.LOG_DB.Where("user_id = ? AND type = ?", u.Id, model.LogTypeConsume).Order("id DESC").Find(&logs).Error)
			require.Len(t, logs, int(calls.Load()))
			if want > 0 {
				require.Equal(t, want, logs[0].Quota)
				require.Equal(t, tc.tier, gjson.Get(logs[0].Other, "matched_tier").String())
				reserved := want
				if tc.n == "2" {
					reserved *= 2
				}
				require.EqualValues(t, reserved, gjson.Get(logs[0].Other, "admin_info.preconsume.reserved_quota").Int())
			}
		})
	}
}
