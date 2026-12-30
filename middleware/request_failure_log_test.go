package middleware

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupRequestFailureLogDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	previousDB, previousLogDB := model.DB, model.LOG_DB
	previousEnabled, previousRedis := constant.ErrorLogEnabled, common.RedisEnabled
	model.DB, model.LOG_DB = db, db
	constant.ErrorLogEnabled = true
	common.RedisEnabled = false
	t.Cleanup(func() {
		model.DB, model.LOG_DB = previousDB, previousLogDB
		constant.ErrorLogEnabled = previousEnabled
		common.RedisEnabled = previousRedis
		sqlDB.Close()
	})
	require.NoError(t, db.AutoMigrate(&model.Log{}, &model.User{}))
	return db
}

func TestRequestFailureMiddlewareDistinguishesInterruptedUpload(t *testing.T) {
	require.NoError(t, i18n.Init())
	router := gin.New()
	router.Use(RequestFailureLog(), BodyStorageCleanup(), RouteTag("relay"))
	router.POST("/v1/responses", func(ctx *gin.Context) {
		ctx.Set("id", 42)
	}, Distribute(), func(ctx *gin.Context) {
		t.Error("invalid request reached relay")
	})
	const incomplete = `{"model":"private-model"`
	for _, scenario := range []struct {
		name   string
		reader io.Reader
		reason string
	}{
		{"interrupted upload", io.MultiReader(strings.NewReader(incomplete), iotest.ErrReader(io.ErrUnexpectedEOF)), "请求传输中断，服务器未收到完整请求"},
		{"malformed JSON", strings.NewReader(incomplete), "请求参数或模型不受支持"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			db := setupRequestFailureLogDB(t)
			request := httptest.NewRequest(http.MethodPost, "/v1/responses", scenario.reader)
			request.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			require.Equal(t, http.StatusBadRequest, recorder.Code)
			var rows []model.Log
			require.NoError(t, db.Find(&rows).Error)
			require.Len(t, rows, 1)
			row := rows[0]
			require.Empty(t, row.ModelName)
			require.Zero(t, row.ChannelId)
			require.Equal(t, scenario.reason, row.Content)
			var fields map[string]any
			require.NoError(t, common.UnmarshalJsonStr(row.Other, &fields))
			require.Equal(t, scenario.reason, fields["failure_reason"])
			require.Equal(t, "invalid_request", fields["error_code"])
			require.Equal(t, "invalid_request", fields["failure_category"])
			require.EqualValues(t, http.StatusBadRequest, fields["http_status"])
			require.EqualValues(t, http.StatusBadRequest, fields["status_code"])
			require.NotContains(t, row.Other, "private-model")
		})
	}
}

func TestRequestFailureMiddlewareRecordsAuthenticatedEarlyRejections(t *testing.T) {
	db := setupRequestFailureLogDB(t)
	for _, tc := range []struct {
		name, tag      string
		userID, status int
	}{
		{"quota", "relay", 42, 429}, {"no_channel", "relay", 42, 503}, {"anonymous", "relay", 0, 401}, {"dashboard", "api", 42, 400},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, db.Session(&gorm.Session{AllowGlobalUpdate: true}).Delete(&model.Log{}).Error)
			r := gin.New()
			r.Use(RequestFailureLog(), RouteTag(tc.tag))
			r.POST("/v1/chat/completions", func(c *gin.Context) {
				if tc.userID > 0 {
					c.Set("id", tc.userID)
				}
				c.Set(common.RequestIdKey, "req-"+tc.name)
				abortWithOpenAiMessage(c, tc.status, "internal diagnostic")
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil))
			require.Equal(t, tc.status, w.Code)
			var rows []model.Log
			require.NoError(t, db.Find(&rows).Error)
			if tc.userID > 0 && tc.tag == "relay" {
				require.Len(t, rows, 1)
				require.Equal(t, "req-"+tc.name, rows[0].RequestId)
			} else {
				require.Empty(t, rows)
			}
		})
	}
}

func TestRequestFailureMiddlewareRelayPanic(t *testing.T) {
	for _, tc := range []struct {
		name      string
		path      string
		userID    int
		committed bool
	}{
		{"claude_before_distribution", "/v1/messages", 42, false},
		{"claude_committed", "/v1/messages", 42, true},
		{"claude_anonymous", "/v1/messages", 0, false},
		{"openai_before_distribution", "/v1/chat/completions", 42, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupRequestFailureLogDB(t)
			r := gin.New()
			r.Use(RequestFailureLog(), RouteTag("relay"))
			r.POST(tc.path, func(c *gin.Context) {
				c.Set("id", tc.userID)
				c.Set("channel_id", 930001)
				c.Set(common.RequestIdKey, "test-early-recovery")
				if tc.committed {
					c.String(http.StatusOK, "committed")
				}
				panic("private panic details")
			})
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, tc.path, nil))
			if tc.committed {
				require.Equal(t, 200, w.Code)
				require.Equal(t, "committed", w.Body.String())
			} else {
				require.Equal(t, 500, w.Code)
				require.Contains(t, w.Body.String(), "test-early-recovery")
				if tc.path == "/v1/messages" {
					var payload map[string]any
					require.NoError(t, common.Unmarshal(w.Body.Bytes(), &payload))
					require.Equal(t, "error", payload["type"])
					errObj, _ := payload["error"].(map[string]any)
					require.Equal(t, "api_error", errObj["type"])
				} else {
					require.Contains(t, w.Body.String(), "new_api_panic")
				}
			}
			require.NotContains(t, w.Body.String(), "private panic details")
			var rows []model.Log
			require.NoError(t, db.Find(&rows).Error)
			if tc.userID == 0 {
				require.Empty(t, rows)
				return
			}
			require.Len(t, rows, 1)
			require.Zero(t, rows[0].ChannelId)
			require.NotContains(t, rows[0].Content+rows[0].Other, "private panic details")
			var detail map[string]any
			require.NoError(t, common.UnmarshalJsonStr(rows[0].Other, &detail))
			require.Equal(t, model.LocalFailureCategory, detail["failure_category"])
			require.Equal(t, "new_api_panic", detail["error_code"])
			require.EqualValues(t, w.Code, detail["http_status"])
			require.EqualValues(t, 500, detail["status_code"])
		})
	}
}

func TestRequestFailureMiddlewarePreservesNonRelayRecovery(t *testing.T) {
	r := gin.New()
	r.Use(RequestFailureLog(), RouteTag("api"))
	r.GET("/api", func(c *gin.Context) { panic("dashboard panic") })
	require.PanicsWithValue(t, "dashboard panic", func() {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api", nil))
	})
}
