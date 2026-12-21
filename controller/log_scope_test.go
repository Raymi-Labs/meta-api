package controller

import (
	"encoding/csv"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestParseAdminLogScope(t *testing.T) {
	for _, tc := range []struct {
		raw string
		ids []int
		bad bool
	}{
		{"", nil, false}, {"1,2,1", []int{1, 2}, false},
		{"0", nil, true}, {"-1", nil, true}, {"1,", nil, true},
		{"bad", nil, true}, {"1 OR 1=1", nil, true},
		{strings.Repeat("1,", 200) + "1", nil, true},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest("GET", "/?channel_ids="+url.QueryEscape(tc.raw)+"&group_vendor=OpenAI", nil)
		scope, err := parseAdminLogScope(c)
		if (err != nil) != tc.bad {
			t.Fatalf("raw=%q err=%v", tc.raw, err)
		}
		if err == nil && (!reflect.DeepEqual(scope.ChannelIDs, tc.ids) || scope.Vendor != "OpenAI") {
			t.Fatalf("raw=%q scope=%+v", tc.raw, scope)
		}
	}
}

func TestLogScopeEndpointsUseSameSelection(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	oldDB, oldLogDB, oldCache, oldLogType := model.DB, model.LOG_DB, common.MemoryCacheEnabled, common.LogSqlType
	model.DB, model.LOG_DB, common.MemoryCacheEnabled, common.LogSqlType = db, db, false, common.DatabaseTypeSQLite
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.MemoryCacheEnabled, common.LogSqlType = oldDB, oldLogDB, oldCache, oldLogType
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})
	if err := db.AutoMigrate(&model.Channel{}, &model.Log{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	for _, channel := range []model.Channel{
		{Id: 1, Name: "muze-a", Status: 1}, {Id: 2, Name: "muze-b", Status: 2},
	} {
		if err := db.Create(&channel).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, row := range []model.Log{
		{Type: model.LogTypeConsume, ChannelId: 1, Group: "OpenAI · 优质", Quota: 10},
		{Type: model.LogTypeConsume, ChannelId: 2, Group: "OpenAI · 独享账号", Quota: 20},
		{Type: model.LogTypeConsume, ChannelId: 2, Group: "Claude · 优质", Quota: 100},
		{Type: model.LogTypeConsume, ChannelId: 3, Group: "OpenAI · 优质", Quota: 1000},
		{Type: model.LogTypeError, ChannelId: 1, Group: "OpenAI · 优质"},
	} {
		row.CreatedAt, row.Username, row.UserId = now-2, "local-test", 1
		if err := db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}
	query := url.Values{
		"group_vendor": {"OpenAI"}, "channel_ids": {"1,2"}, "type": {"2"},
		"username":        {" 001 "},
		"start_timestamp": {strconv.FormatInt(now-20, 10)}, "end_timestamp": {strconv.FormatInt(now, 10)},
		"page_size": {"1"}, "p": {"1"},
	}.Encode()
	// A numeric username must not leak into an exact user-ID query.
	if err := db.Create(&model.Log{
		UserId: 10, Username: "1", CreatedAt: now - 2, Type: model.LogTypeConsume,
		ChannelId: 1, Group: "OpenAI · 优质", Quota: 999,
	}).Error; err != nil {
		t.Fatal(err)
	}
	call := func(handler gin.HandlerFunc) map[string]interface{} {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/?"+query, nil)
		handler(c)
		var body map[string]interface{}
		if err := common.Unmarshal(w.Body.Bytes(), &body); err != nil || body["success"] != true {
			t.Fatalf("request failed: %s %v", w.Body.String(), err)
		}
		return body
	}
	list := call(GetAllLogs)["data"].(map[string]interface{})
	if list["total"] != float64(2) || len(list["items"].([]interface{})) != 1 {
		t.Fatalf("list mismatch: %+v", list)
	}
	stat := call(GetLogsStat)["data"].(map[string]interface{})
	if stat["quota"] != float64(30) || stat["rpm"] != float64(2) {
		t.Fatalf("stat mismatch: %+v", stat)
	}
	summary := call(GetLogGroupSummary)["data"].([]interface{})
	if len(summary) != 2 {
		t.Fatalf("summary mismatch: %+v", summary)
	}
	var count, quota float64
	for _, item := range summary {
		row := item.(map[string]interface{})
		count += row["request_count"].(float64)
		quota += row["quota"].(float64)
	}
	if count != 2 || quota != 30 {
		t.Fatalf("summary mismatch: %+v", summary)
	}
	top := call(GetTopUsers)["data"].(map[string]interface{})["by_quota"].([]interface{})
	quota = 0
	for _, item := range top {
		quota += item.(map[string]interface{})["quota"].(float64)
	}
	if quota != 30 {
		t.Fatalf("top-users scope mismatch: %+v", top)
	}
	// Plain text input resolves all matching names, including disabled channels.
	for _, tc := range []struct {
		input string
		count float64
		quota float64
	}{
		{"MUZE", 2, 30},
		{"1，2", 2, 30},
		{"9999", 0, 0},
		{"no-such-upstream", 0, 0},
		{"%_", 0, 0},
	} {
		t.Run(tc.input, func(t *testing.T) {
			values, err := url.ParseQuery(query)
			if err != nil {
				t.Fatal(err)
			}
			values.Del("channel_ids")
			values.Set("channel_keyword", tc.input)
			query = values.Encode()
			list := call(GetAllLogs)["data"].(map[string]interface{})
			stat := call(GetLogsStat)["data"].(map[string]interface{})
			if list["total"] != tc.count || stat["quota"] != tc.quota {
				t.Fatalf("name/ID scope mismatch: list=%+v stat=%+v", list, stat)
			}
			rows := call(GetLogGroupSummary)["data"].([]interface{})
			sum := float64(0)
			for _, row := range rows {
				sum += row.(map[string]interface{})["quota"].(float64)
			}
			if sum != tc.quota {
				t.Fatalf("summary scope mismatch: %+v", rows)
			}
			users := call(GetTopUsers)["data"].(map[string]interface{})["by_quota"].([]interface{})
			sum = 0
			for _, row := range users {
				sum += row.(map[string]interface{})["quota"].(float64)
			}
			if sum != tc.quota {
				t.Fatalf("top-users scope mismatch: %+v", users)
			}
		})
	}
}

func TestAdminLogUserIdentityParityAcrossAllEndpoints(t *testing.T) {
	db := setupLogExportDB(t)
	require.NoError(t, db.AutoMigrate(&model.User{}))
	users := []model.User{
		{Id: 301, Username: "google_301", DisplayName: "Sample Person", Email: "fixture-user@example.com", AffCode: "aff-301"},
		{Id: 302, Username: "google_3010", DisplayName: "fixture-user@example.com", Email: "other@example.com", AffCode: "aff-302"},
		{Id: 303, Username: "deleted_user", DisplayName: "google_301", Email: "deleted@example.com", AffCode: "aff-303"},
		{Id: 304, Username: "dup_a", DisplayName: "Dup Name", Email: "dup@example.com", AffCode: "aff-304"},
		{Id: 305, Username: "dup_b", DisplayName: "Dup Name", Email: "DUP@example.com", AffCode: "aff-305"},
	}
	for i := range users {
		if err := db.Create(&users[i]).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Delete(&model.User{}, 303).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()
	logs := []model.Log{
		{UserId: 301, Username: "google_301", CreatedAt: now - 3, Type: model.LogTypeConsume, Group: "default", Quota: 100},
		{UserId: 301, Username: "old_google_name", CreatedAt: now - 2, Type: model.LogTypeConsume, Group: "default", Quota: 50},
		{UserId: 302, Username: "google_3010", CreatedAt: now - 2, Type: model.LogTypeConsume, Group: "default", Quota: 900},
		{UserId: 303, Username: "deleted_user", CreatedAt: now - 2, Type: model.LogTypeConsume, Group: "default", Quota: 75},
		{UserId: 304, Username: "dup_a", CreatedAt: now - 2, Type: model.LogTypeConsume, Group: "default", Quota: 30},
		{UserId: 305, Username: "dup_b", CreatedAt: now - 1, Type: model.LogTypeConsume, Group: "default", Quota: 40},
	}
	for i := range logs {
		if err := db.Create(&logs[i]).Error; err != nil {
			t.Fatal(err)
		}
	}

	query := func(keyword string) url.Values {
		return url.Values{
			"username": {keyword}, "start_timestamp": {strconv.FormatInt(now-20, 10)},
			"end_timestamp": {strconv.FormatInt(now+5, 10)}, "page_size": {"20"},
		}
	}
	call := func(handler gin.HandlerFunc, q url.Values, caller int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest("GET", "/?"+q.Encode(), nil)
		c.Set("id", caller)
		handler(c)
		return w
	}
	read := func(handler gin.HandlerFunc, q url.Values, caller int, dest any) {
		t.Helper()
		w := call(handler, q, caller)
		body := struct {
			Success bool
			Data    any
		}{Data: dest}
		require.NoError(t, common.Unmarshal(w.Body.Bytes(), &body))
		require.True(t, body.Success, w.Body.String())
	}
	type page struct {
		Total int
		Items []model.Log
		Match string `json:"user_match"`
	}
	csvRows := func(handler gin.HandlerFunc, q url.Values, caller int) [][]string {
		t.Helper()
		w := call(handler, q, caller)
		require.Equal(t, 200, w.Code, w.Body.String())
		records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(w.Body.String(), "\ufeff"))).ReadAll()
		require.NoError(t, err)
		return records[1:]
	}
	checkAdmin := func(q url.Values, count, quota int) {
		t.Helper()
		var list page
		read(GetAllLogs, q, 1, &list)
		require.Equal(t, count, list.Total)
		require.Len(t, list.Items, count)
		if list.Match != "" {
			q.Set("user_match", list.Match)
		}
		var stat model.Stat
		read(GetLogsStat, q, 1, &stat)
		require.Equal(t, quota, stat.Quota)
		var groups []model.LogGroupSummary
		read(GetLogGroupSummary, q, 1, &groups)
		var gSum int64
		for _, g := range groups {
			gSum += g.Quota
		}
		require.EqualValues(t, quota, gSum)
		var top struct {
			ByQuota []model.TopUserStat `json:"by_quota"`
		}
		read(GetTopUsers, q, 1, &top)
		sum := 0
		for _, user := range top.ByQuota {
			sum += user.Quota
		}
		require.Equal(t, quota, sum)
		rows := csvRows(ExportAllLogs, q, 1)
		require.Len(t, rows, count)
		for i, row := range rows {
			require.Equal(t, strconv.Itoa(list.Items[i].Id), row[12])
			require.Equal(t, strconv.Itoa(list.Items[i].UserId), row[13])
		}
	}

	for _, tc := range []struct {
		keyword      string
		count, quota int
		match        string
	}{
		{"fixture-user@example.com", 2, 150, "ids:301"},
		{"FIXTURE-USER@EXAMPLE.COM", 2, 150, "ids:301"},
		{"google_301", 2, 150, "ids:301"},
		{"sample person", 2, 150, "ids:301"},
		{"301", 2, 150, ""},
		{"deleted@example.com", 1, 75, "ids:303"},
		{"dup@example.com", 2, 70, "ids:304,305"},
		{"Dup Name", 2, 70, "ids:304,305"},
		{"name:old_google_name", 1, 50, ""},
		{"old_google", 1, 50, "contains"},
		{"nobody@example.com", 0, 0, "contains"},
	} {
		t.Run(tc.keyword, func(t *testing.T) {
			q := query(tc.keyword)
			checkAdmin(q, tc.count, tc.quota)
			require.Equal(t, tc.match, q.Get("user_match"))
		})
	}

	// The same submitted query survives a display-name transfer. Resubmitting
	// the original text, or a previously fuzzy term, re-evaluates the directory.
	q := query("Sample Person")
	q.Set("page_size", "1")
	var first page
	read(GetAllLogs, q, 1, &first)
	require.Equal(t, "ids:301", first.Match)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 301).UpdateColumn("display_name", "old_google").Error)
	require.NoError(t, db.Model(&model.User{}).Where("id = ?", 302).UpdateColumn("display_name", "Sample Person").Error)
	q.Set("user_match", first.Match)
	q.Set("p", "2")
	var second page
	read(GetAllLogs, q, 1, &second)
	require.Len(t, second.Items, 1)
	require.Equal(t, 301, second.Items[0].UserId)
	require.NotEqual(t, first.Items[0].Id, second.Items[0].Id)
	q.Del("p")
	q.Del("page_size")
	checkAdmin(q, 2, 150)
	checkAdmin(query("Sample Person"), 1, 900)
	fuzzy := query("old_google")
	fuzzy.Set("user_match", "contains")
	checkAdmin(fuzzy, 1, 50)
	checkAdmin(query("old_google"), 2, 150)

	selfQ := query("fixture-user@example.com")
	selfQ.Set("user_match", "ids:301")
	var self page
	read(GetUserLogs, selfQ, 302, &self)
	require.Empty(t, self.Match)
	require.Len(t, self.Items, 1)
	require.Equal(t, 302, self.Items[0].UserId)
	var stat model.Stat
	read(GetLogsSelfStat, selfQ, 302, &stat)
	require.Equal(t, 900, stat.Quota)
	require.Len(t, csvRows(ExportUserLogs, selfQ, 302), 1)
}

func TestAdminLogUserMatchRejectsInvalidFilters(t *testing.T) {
	for _, tc := range []struct{ keyword, match string }{
		{"", "ids:1"}, {"1", "contains"}, {"name:old", "ids:2"},
		{"sample", ""}, {"sample", "other"}, {"sample", "ids:"}, {"sample", "ids:1,0"},
		{"sample", "ids:2,1"}, {"sample", "ids:1,1"}, {"sample", "ids:-1"},
		{"sample", "ids:1,2,"}, {"sample", "ids:" + strings.Repeat("9", 30)},
		{"sample", "ids:" + strings.Repeat("1,", 200) + "2"},
	} {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		q := url.Values{"username": {tc.keyword}, "user_match": {tc.match}}
		c.Request = httptest.NewRequest("GET", "/?"+q.Encode(), nil)
		_, err := readUsageLogFilters(c, true)
		require.Error(t, err, "keyword=%q match=%q", tc.keyword, tc.match)
	}
}
