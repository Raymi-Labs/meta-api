package router

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPublicTaskAndHistoryResponses(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldRedis, oldMemory, oldSQLite := common.RedisEnabled, common.MemoryCacheEnabled, common.UsingSQLite
	model.DB, model.LOG_DB = db, db
	common.RedisEnabled, common.MemoryCacheEnabled, common.UsingSQLite = false, false, true
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.RedisEnabled, common.MemoryCacheEnabled, common.UsingSQLite = oldRedis, oldMemory, oldSQLite
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.Task{}, &model.Channel{}, &model.Midjourney{}))
	owner := model.User{Id: 97291, Username: "video-fetch-owner", Group: "default", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Quota: 100000, AffCode: "videoowner"}
	require.NoError(t, db.Create(&owner).Error)
	token := model.Token{UserId: owner.Id, Key: "videofetchregressionkey0123456789abcdefghijklmnopqrstuvwxyz", Name: "video-fetch", Status: common.TokenStatusEnabled, ExpiredTime: -1, RemainQuota: 100000}
	require.NoError(t, db.Create(&token).Error)

	task := model.Task{TaskID: "task_audit", UserId: owner.Id, ChannelId: 11, Status: model.TaskStatusFailure, Platform: constant.TaskPlatformSuno, FailReason: "上游 AUDIT_PRIVATE", Data: []byte(`{"detail":"AUDIT_RAW"}`), Properties: model.Properties{OriginModelName: "suno_music", UpstreamModelName: "AUDIT_MAP"}}
	require.NoError(t, db.Create(&task).Error)
	mj := model.Midjourney{UserId: owner.Id, MjId: "mj_audit", Status: "FAILURE", FailReason: "上游任务超时（超过1小时）", Description: "AUDIT_DESCRIPTION", Properties: `{"vendor":"AUDIT_PROPERTIES"}`}
	require.NoError(t, db.Create(&mj).Error)
	require.NoError(t, db.Create(&model.Task{TaskID: "song_ok", UserId: owner.Id, Platform: constant.TaskPlatformSuno, Status: model.TaskStatusSuccess, Data: []byte(`[{"title":"lyrics","audio_url":"https://example.invalid/song","metadata":{"duration":34,"error_message":"AUDIT_ERROR"}}]`)}).Error)
	r := gin.New()
	SetRelayRouter(r)
	self := gin.New()
	self.Use(func(c *gin.Context) { c.Set("id", owner.Id); c.Next() })
	self.GET("/api/task/self", controller.GetUserTask)
	require.NoError(t, db.AutoMigrate(&model.Log{}))
	service.LogTaskRefund(&task, "上游 AUDIT_REFUND")
	require.NoError(t, db.Create(&model.Log{UserId: owner.Id, CreatedAt: common.GetTimestamp(), Type: model.LogTypeConsume, TokenId: token.Id, ModelName: "gemini-3", Content: "上游没有返回计费信息，无法扣费（可能是上游超时），其他（可能是上游超时）", ChannelId: 11, Other: `{"upstream_model_name":"AUDIT_MAP"}`}).Error)
	t.Run("public token history", func(t *testing.T) {
		entries, _, err := model.GetPublicTokenLogsByTokenIDs([]int{token.Id}, 0, 0, 0, 10)
		require.NoError(t, err)
		require.Len(t, entries, 1)
		require.NotContains(t, entries[0].Content, "上游")
	})
	self.GET("/api/log/self", controller.GetUserLogs)
	self.GET("/api/log/self/export", controller.ExportUserLogs)
	for _, path := range []string{"/api/log/self", "/api/log/self/export"} {
		t.Run(path, func(t *testing.T) {
			now := common.GetTimestamp()
			w := httptest.NewRecorder()
			self.ServeHTTP(w, httptest.NewRequest("GET", path+"?start_timestamp="+strconv.FormatInt(now-60, 10)+"&end_timestamp="+strconv.FormatInt(now+60, 10), nil))
			out := w.Body.String()
			require.Equal(t, 200, w.Code)
			if path == "/api/log/self/export" {
				require.GreaterOrEqual(t, strings.Count(out, "\n"), 3)
			} else {
				require.Contains(t, out, `"total":2`)
			}
			if strings.Contains(strings.ToUpper(out), "AUDIT_") || strings.Contains(out, "上游") {
				t.Error("marker returned")
			}
		})
	}

	self.GET("/api/mj/self", controller.GetUserMidjourney)
	for _, path := range []string{"/api/task/self", "/api/mj/self", "/suno/fetch/task_audit", "/mj/task/mj_audit/fetch"} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", path, nil)
			req.Header.Set("Authorization", "Bearer sk-"+token.Key)
			if strings.HasPrefix(path, "/api/") {
				self.ServeHTTP(w, req)
			} else {
				r.ServeHTTP(w, req)
			}
			out := w.Body.String()
			require.Contains(t, out, "_audit")
			if path == "/api/task/self" {
				require.Contains(t, out, "https://example.invalid/song")
				require.Contains(t, out, "lyrics")
			}
			if strings.Contains(out, "AUDIT_") || strings.Contains(out, "上游") {
				t.Error("marker returned")
			}
		})
	}
	var stored model.Task
	require.NoError(t, db.Where("task_id = ?", task.TaskID).First(&stored).Error)
	require.Equal(t, task.FailReason, stored.FailReason)
	var raw model.Log
	require.NoError(t, db.Where("type = ?", model.LogTypeRefund).First(&raw).Error)
	require.Contains(t, raw.Other, "AUDIT_REFUND")
}

func TestMidjourneyPublicSubmission(t *testing.T) {
	api := setupEnterpriseAPI(t, false)
	require.NoError(t, model.DB.AutoMigrate(&model.PulseWalletReservation{}, &model.PulseFundingLedger{}))
	calls := api.relayTo(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"code":24,"description":"上游 private-message","result":"private-result","properties":{"detail":"private-extension"}}`)
	})
	old := ratio_setting.ModelPrice2JSONString()
	t.Cleanup(func() { require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(old)) })
	require.NoError(t, ratio_setting.UpdateModelPriceByJSONString(`{"mj_imagine":0.01}`))
	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", 1).Updates(map[string]any{"type": constant.ChannelTypeMidjourney, "models": "mj_imagine"}).Error)
	require.NoError(t, model.DB.Create(&model.Ability{Group: "default", Model: "mj_imagine", ChannelId: 1, Enabled: true}).Error)
	u := api.user("mj-owner")
	require.NoError(t, model.DB.Model(u).Update("quota", 100000).Error)
	token := api.token(u, "mj-test", model.TokenPayerPersonal, nil)
	w := api.relayCall(token, "POST", "/mj/submit/imagine", `{"prompt":"test"}`)
	require.Equal(t, int32(1), calls.Load(), w.Body.String())
	require.Contains(t, w.Body.String(), `"code":24`)
	require.NotContains(t, w.Body.String(), "private-")
	require.NotContains(t, w.Body.String(), "上游")
	missing := api.relayCall(token, "GET", "/mj/task/missing/fetch", "")
	require.NotContains(t, missing.Body.String(), "upstream_error")
}
