package router

import (
	"embed"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func TestPinnedChannelRejectsUnknownModelBeforeRelay(t *testing.T) {
	api := setupEnterpriseAPI(t, true)
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"input_tokens":7}`))
	})
	operation_setting.SelfUseModeEnabled = false // relayTo restores the original value.
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Update("type", constant.ChannelTypeAnthropic).Error)
	user := api.user("pin-root")
	require.NoError(t, model.DB.Model(user).Update("quota", 123456).Error)
	token := api.token(user, "pin", model.TokenPayerPersonal, nil)
	pinned := *token
	pinned.Key += "-1"
	const unknown = `{"model":"claude-diagnostic-nonexistent-model","messages":[{"role":"user","content":"hi"}],"max_tokens":128}`
	for _, tc := range []struct {
		name, path string
		key        *model.Token
	}{
		{"automatic", "/v1/messages", token},
		{"pinned", "/v1/messages", &pinned},
		{"count", countPath, &pinned},
		{"chat", "/v1/chat/completions", &pinned},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := api.relayCall(tc.key, http.MethodPost, tc.path, unknown)
			require.Equal(t, http.StatusNotFound, w.Code, w.Body.String())
			if tc.path == "/v1/chat/completions" {
				require.Equal(t, "model_not_found", gjson.Get(w.Body.String(), "error.code").Str)
			} else {
				require.Equal(t, "error", gjson.Get(w.Body.String(), "type").Str)
				require.Equal(t, "not_found_error", gjson.Get(w.Body.String(), "error.type").Str)
			}
		})
	}
	limited := api.token(user, "limited", model.TokenPayerPersonal, map[string]any{"model_limits_enabled": true, "model_limits": "model-a"})
	limited.Key += "-1"
	w := api.relayCall(limited, http.MethodPost, "/v1/messages", unknown)
	require.Equal(t, http.StatusForbidden, w.Code, w.Body.String())
	require.Equal(t, "permission_error", gjson.Get(w.Body.String(), "error.type").Str)

	// A configured model without a price is a server configuration failure.
	known := strings.Replace(unknown, "claude-diagnostic-nonexistent-model", "model-a", 1)
	w = api.relayCall(&pinned, http.MethodPost, "/v1/messages", known)
	require.Equal(t, http.StatusInternalServerError, w.Code, w.Body.String())
	require.Equal(t, "api_error", gjson.Get(w.Body.String(), "error.type").Str)
	require.Zero(t, calls.Load())
	require.Equal(t, 123456, api.personalQuota(user))
	w = api.relayCall(&pinned, http.MethodPost, countPath, known)
	require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	require.JSONEq(t, `{"input_tokens":7}`, w.Body.String())
	require.EqualValues(t, 1, calls.Load())
}

func TestClaudeMissingRouteNeverRedirectsToFrontend(t *testing.T) {
	original := common.IsMasterNode
	common.IsMasterNode = false
	t.Cleanup(func() { common.IsMasterNode = original })
	for _, base := range []string{"", "https://frontend.example"} {
		t.Setenv("FRONTEND_BASE_URL", base)
		r := gin.New()
		SetRouter(r, embed.FS{}, []byte("web"))
		for _, path := range []string{"/v1/messages", "/v1/messages/count_tokens?key=private"} {
			auth := httptest.NewRecorder()
			r.ServeHTTP(auth, httptest.NewRequest(http.MethodPost, path, nil))
			require.Equal(t, http.StatusUnauthorized, auth.Code)
			require.Equal(t, "error", gjson.Get(auth.Body.String(), "type").Str)
			require.Equal(t, "authentication_error", gjson.Get(auth.Body.String(), "error.type").Str)
			require.NotContains(t, auth.Body.String(), "private")
		}
		for _, path := range []string{"/v1/messages/count_tokens/unknown?key=private", "/v1/messages/batches", "/v1/messages/%EF%BC%9Ftest"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, path, nil))
			require.Equal(t, http.StatusNotFound, w.Code)
			require.Empty(t, w.Header().Get("Location"))
			require.Equal(t, "error", gjson.Get(w.Body.String(), "type").Str)
			require.Equal(t, "not_found_error", gjson.Get(w.Body.String(), "error.type").Str)
			require.NotContains(t, w.Body.String(), "private")
		}
	}
}
