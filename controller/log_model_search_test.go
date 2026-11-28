package controller

import (
	"encoding/csv"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

// Exercise the HTTP consumers, including the self/admin split and CSV. Records
// with an old username still belong to the same immutable user ID.
func TestUsageLogModelSearchHTTP(t *testing.T) {
	db := setupLogExportDB(t)
	require.NoError(t, db.AutoMigrate(&model.Token{}))
	now := time.Now().Unix()
	for _, r := range []struct {
		user  int
		model string
		age   int64
		quota int
	}{
		{1, "gpt-5.6-sol", 3600, 500}, {1, "gpt-5.6-sol-mini", 0, 1}, {1, "gpt-6.2-sol", 0, 2}, {1, "gpt-6.2-sol", 0, 4}, {1, "gpt-6.1-terra", 0, 8}, {2, "sol", 0, 32},
	} {
		require.NoError(t, db.Create(&model.Log{UserId: r.user, Username: "old-name", ModelName: r.model, CreatedAt: now - r.age, Group: "default", Type: model.LogTypeConsume, Quota: r.quota, PromptTokens: 10, CompletionTokens: 1}).Error)
	}
	call := func(handler gin.HandlerFunc, kw, page, hint string, extra url.Values) *httptest.ResponseRecorder {
		q := url.Values{"start_timestamp": {strconv.FormatInt(now-20, 10)}, "end_timestamp": {strconv.FormatInt(now+20, 10)}, "model_keyword": {kw}, "page_size": {"2"}, "p": {page}}
		if hint != "" {
			q.Set("model_keyword_match", hint)
		}
		for key, v := range extra {
			q[key] = v
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/?"+q.Encode(), nil)
		c.Set("id", 1)
		c.Set("username", "new-name")
		handler(c)
		return w
	}
	type pageData struct {
		Total int
		Items []model.Log
		Kind  string `json:"model_keyword_match"`
	}
	list := func(h gin.HandlerFunc, kw, p, hint string, extra url.Values) pageData {
		var v struct {
			Success bool
			Message string
			Data    pageData
		}
		require.NoError(t, common.Unmarshal(call(h, kw, p, hint, extra).Body.Bytes(), &v))
		require.True(t, v.Success, v.Message)
		return v.Data
	}
	value := func(h gin.HandlerFunc, kw, hint string) (q int, rpm int) {
		var v struct {
			Success bool
			Data    model.Stat
		}
		require.NoError(t, common.Unmarshal(call(h, kw, "1", hint, nil).Body.Bytes(), &v))
		require.True(t, v.Success)
		return v.Data.Quota, v.Data.Rpm
	}
	csvModels := func(h gin.HandlerFunc, kw, hint string) []string {
		w := call(h, kw, "1", hint, nil)
		require.Equal(t, 200, w.Code, w.Body.String())
		rr, e := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
		require.NoError(t, e)
		var vv []string
		for _, r := range rr[1:] {
			vv = append(vv, r[4])
		}
		return vv
	}
	for _, kw := range []string{"sol", "SOL", " sol "} {
		v := list(GetUserLogs, kw, "1", "", nil)
		require.Equal(t, "contains", v.Kind)
		require.Equal(t, 3, v.Total)
		require.Len(t, v.Items, 2)
		q, r := value(GetLogsSelfStat, kw, v.Kind)
		require.Equal(t, 7, q)
		require.Equal(t, 3, r)
		require.ElementsMatch(t, []string{"gpt-5.6-sol-mini", "gpt-6.2-sol", "gpt-6.2-sol"}, csvModels(ExportUserLogs, kw, v.Kind))
	}
	v := list(GetUserLogs, "sol", "2", "contains", nil)
	require.Equal(t, 3, v.Total)
	require.Len(t, v.Items, 1)
	for _, h := range []gin.HandlerFunc{GetAllLogs, GetUserLogs} {
		exact := list(h, "gpt-5.6-sol", "1", "", nil)
		require.Equal(t, "exact", exact.Kind)
		require.Zero(t, exact.Total)
	}
	q, r := value(GetLogsSelfStat, "gpt-5.6-sol", "exact")
	require.Zero(t, q)
	require.Zero(t, r)
	require.Empty(t, csvModels(ExportUserLogs, "gpt-5.6-sol", "exact"))
	admin := list(GetAllLogs, "sol", "1", "", nil)
	require.Equal(t, "exact", admin.Kind)
	require.Equal(t, 1, admin.Total)
	q, r = value(GetLogsStat, "sol", admin.Kind)
	require.Equal(t, 32, q)
	require.Equal(t, 1, r)
	require.Equal(t, []string{"sol"}, csvModels(ExportAllLogs, "sol", admin.Kind))
	var summary struct {
		Success bool
		Data    []model.LogGroupSummary
	}
	require.NoError(t, common.Unmarshal(call(GetLogGroupSummary, "sol", "1", admin.Kind, nil).Body.Bytes(), &summary))
	require.True(t, summary.Success)
	require.Len(t, summary.Data, 1)
	require.EqualValues(t, 32, summary.Data[0].Quota)
	var top struct {
		Success bool
		Data    struct {
			ByQuota []model.TopUserStat `json:"by_quota"`
		}
	}
	require.NoError(t, common.Unmarshal(call(GetTopUsers, "sol", "1", admin.Kind, nil).Body.Bytes(), &top))
	require.True(t, top.Success)
	require.Len(t, top.Data.ByQuota, 1)
	require.Equal(t, 32, top.Data.ByQuota[0].Quota)
	q, _ = value(GetLogsSelfStat, "", "")
	require.Equal(t, 15, q)
	// A payer boundary also applies to name recognition, not just the final rows.
	require.NoError(t, db.Create(&model.Token{Id: 70, UserId: 1, Key: "log-search-fixture", EnterpriseId: 9}).Error)
	require.NoError(t, db.Create(&model.Log{UserId: 1, TokenId: 70, ModelName: "terra", CreatedAt: now, Type: model.LogTypeConsume}).Error)
	for _, tc := range []struct{ payer, kind, name string }{{"enterprise", "exact", "terra"}, {"personal", "contains", "gpt-6.1-terra"}} {
		v := list(GetUserLogs, "terra", "1", "", url.Values{"payer": {tc.payer}})
		require.Equal(t, tc.kind, v.Kind)
		require.Len(t, v.Items, 1)
		require.Equal(t, tc.name, v.Items[0].ModelName)
	}
	// A newly seen exact ID cannot change a previously pinned substring search.
	require.NoError(t, db.Create(&model.Log{UserId: 1, ModelName: "sol", Type: model.LogTypeConsume, CreatedAt: now, Quota: 64}).Error)
	require.Equal(t, 4, list(GetUserLogs, "sol", "1", "contains", nil).Total)
	require.Equal(t, 1, list(GetUserLogs, "sol", "1", "", nil).Total)
	require.Equal(t, 2, list(GetUserLogs, "", "1", "", url.Values{"model_name": {"gpt-6.2-sol"}}).Total)
	require.Equal(t, 4, list(GetUserLogs, "", "1", "", url.Values{"model_name": {"%sol%"}}).Total)
	for _, h := range []gin.HandlerFunc{GetUserLogs, GetAllLogs, GetLogsSelfStat, GetLogsStat, GetTopUsers, GetLogGroupSummary, ExportUserLogs, ExportAllLogs} {
		for _, tc := range []struct {
			k, mode string
			extra   url.Values
		}{{"sol", "invalid", nil}, {"sol", "", url.Values{"model_name": {"no"}}}, {"x", "", nil}, {"", "contains", nil}} {
			var v struct {
				Success bool
				Message string
			}
			w := call(h, tc.k, "1", tc.mode, tc.extra)
			require.NoError(t, common.Unmarshal(w.Body.Bytes(), &v))
			require.False(t, v.Success)
			require.NotEmpty(t, v.Message)
		}
	}
}
