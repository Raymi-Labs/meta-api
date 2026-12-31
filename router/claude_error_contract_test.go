package router

import (
	"embed"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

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
