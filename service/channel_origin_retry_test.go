package service

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestGatewayRetryOriginExclusion(t *testing.T) {
	ch := &model.Channel{Id: 7, BaseURL: common.GetPointer("https://Proxy.EXAMPLE/v1/?x=1")}
	for _, status := range []int{502, 503, 504} {
		for _, mapped := range []bool{true, false} {
			e := types.NewErrorWithStatusCode(errors.New("gateway"), types.ErrorCodeBadResponseStatusCode, status, types.ErrOptionWithSkipRetry())
			if mapped {
				e.StatusCode, e.UpstreamStatusCode = 400, status
			}
			p := &RetryParam{}
			ApplyChannelFailureRetryExclusion(p, ch, e)
			ApplyChannelFailureRetryExclusion(p, ch, e)
			require.Equal(t, []int{7}, p.ExcludeChannels)
			require.Equal(t, map[string]bool{"https://proxy.example/v1": true}, p.AvoidBaseURLs)
		}
	}
	p := &RetryParam{}
	e := types.NewErrorWithStatusCode(errors.New("headers"), types.ErrorCodeDoRequestFailed, 500, types.ErrOptionWithSkipRetry())
	ApplyChannelFailureRetryExclusion(p, ch, e)
	require.Empty(t, p.AvoidBaseURLs)
	e.ResponseHeaderTimeout = true
	ApplyChannelFailureRetryExclusion(p, ch, e)
	require.True(t, p.AvoidBaseURLs["https://proxy.example/v1"])
	for _, base := range []*string{nil, common.GetPointer(""), common.GetPointer("  ")} {
		p := &RetryParam{}
		ApplyChannelFailureRetryExclusion(p, &model.Channel{Id: 8, Type: constant.ChannelTypeOpenAI, BaseURL: base}, e)
		require.Empty(t, p.AvoidBaseURLs)
		require.Equal(t, []int{8}, p.ExcludeChannels)
	}
}

func TestWrappedUpstreamTimeoutOrigin(t *testing.T) {
	parse := func(status int, body string) *types.NewAPIError {
		w := httptest.NewRecorder()
		w.WriteHeader(status)
		_, _ = w.WriteString(body)
		return RelayErrorHandler(t.Context(), w.Result(), false)
	}
	const body = `{"type":"error","error":{"type":"timeout_error","message":"bad response status code 504"}}`
	mapped := parse(500, body)
	ResetStatusCode(mapped, `{"500":400}`)
	require.Equal(t, 400, mapped.StatusCode)
	local := relaycommon.NewAPIErrorFromParamOverride(&relaycommon.ParamOverrideReturnError{
		StatusCode: 500, Type: "timeout_error", Code: "timeout_error", Message: "bad response status code 504",
	})
	for _, tc := range []struct {
		name string
		err  *types.NewAPIError
		want bool
	}{
		{"native_claude", types.WithClaudeError(types.ClaudeError{Type: "timeout_error", Message: "bad response status code 504"}, 500), true},
		{"upstream_http_500", parse(500, body), true},
		{"mapped_http_500", mapped, true},
		{"structured_code", parse(500, `{"error":{"code":"timeout_error","message":"timeout"}}`), true},
		{"quoted_message", parse(500, `{"error":{"type":"api_error","message":"timeout_error: bad response status code 504"}}`), false},
		{"unrelated_type", parse(500, `{"error":{"type":"not_timeout_error","message":"bad response status code 504"}}`), false},
		{"bad_request", parse(400, body), false},
		{"local_override", local, false},
		{"local_timeout", types.NewError(errors.New("bad response status code 504"), "timeout_error"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &RetryParam{}
			before := *tc.err
			require.Equal(t, tc.want, IsWrappedUpstreamTimeout(tc.err))
			ApplyChannelFailureRetryExclusion(p, &model.Channel{Id: 7, BaseURL: common.GetPointer("https://proxy.example/")}, tc.err)
			require.Equal(t, tc.want, p.AvoidBaseURLs["https://proxy.example"])
			require.Equal(t, []int{7}, p.ExcludeChannels)
			require.Equal(t, before, *tc.err)
		})
	}
}

func TestGatewayRetryOriginStaysInAuthorizedGroup(t *testing.T) {
	oldDB, oldLog, oldCache := model.DB, model.LOG_DB, common.MemoryCacheEnabled
	oldAuto, oldGroups, oldRatio := setting.AutoGroups2JsonString(), setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	model.DB, model.LOG_DB = db, db
	t.Cleanup(func() {
		model.DB, model.LOG_DB, common.MemoryCacheEnabled = oldDB, oldLog, oldCache
		model.InitChannelCache()
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAuto))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatio))
		sqlDB, _ := db.DB()
		_ = sqlDB.Close()
	})
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["primary","backup"]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"primary":"","backup":""}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"primary":1,"backup":3}`))
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	const name = "origin-test"
	for i, v := range []struct {
		group, url string
		priority   int64
	}{{"primary", "https://a.example", 100}, {"primary", "https://A.example/?q=2", 99}, {"primary", "https://b.example", 10}, {"backup", "https://c.example", 200}} {
		id := i + 1
		require.NoError(t, db.Create(&model.Channel{Id: id, Name: fmt.Sprint(id), Type: constant.ChannelTypeOpenAI, Models: name, Group: v.group, BaseURL: &v.url, Priority: &v.priority, Status: common.ChannelStatusEnabled}).Error)
		require.NoError(t, db.Create(&model.Ability{Group: v.group, Model: name, ChannelId: id, Enabled: true, Priority: &v.priority, Weight: 1}).Error)
	}
	for _, cache := range []bool{false, true} {
		common.MemoryCacheEnabled = cache
		model.InitChannelCache()
		for _, mode := range []string{"fixed", "auto", "preferred", "model_groups"} {
			for _, capacity := range []bool{false, true} {
				t.Run(fmt.Sprintf("cache=%t/%s/candidates=%t", cache, mode, capacity), func(t *testing.T) {
					pick := func(allowed []int) int {
						c, _ := gin.CreateTestContext(httptest.NewRecorder())
						c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
						common.SetContextKey(c, constant.ContextKeyUserGroup, "member")
						p := &RetryParam{Ctx: c, TokenGroup: "primary", ModelName: name, AllowedChannels: allowed}
						timeout := types.WithClaudeError(types.ClaudeError{Type: "timeout_error", Message: "bad response status code 504"}, 500)
						ApplyChannelFailureRetryExclusion(p, &model.Channel{Id: 1, BaseURL: common.GetPointer("https://a.example")}, timeout)
						switch mode {
						case "auto":
							p.TokenGroup = "auto"
						case "preferred":
							common.SetContextKey(c, constant.ContextKeyTokenAutoGroupFallback, true)
						case "model_groups":
							common.SetContextKey(c, constant.ContextKeyTokenRoutingConfig, `{"groups":["primary","backup"],"model_groups":{"origin-test":["primary","backup"]}}`)
						}
						if capacity {
							items, g, err := CacheGetSatisfiedChannelCandidates(p)
							require.NoError(t, err)
							require.Equal(t, "primary", g)
							require.Len(t, items, 1)
							return items[0].Id
						}
						ch, g, err := CacheGetRandomSatisfiedChannel(p)
						require.NoError(t, err)
						require.Equal(t, "primary", g)
						require.NotNil(t, ch)
						return ch.Id
					}
					require.Equal(t, 3, pick(nil), "independent origin in a lower tier")
					require.Equal(t, 2, pick([]int{1, 2, 4}), "fallback in the same group before the costlier backup")
				})
			}
		}
	}
	// A failed DB query must be surfaced immediately, with no widening retry.
	common.MemoryCacheEnabled = false
	var queries int
	dbErr := errors.New("fixture read failed")
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register("fixture-error", func(q *gorm.DB) { queries++; q.AddError(dbErr) }))
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/messages", nil)
	common.SetContextKey(c, constant.ContextKeyUserGroup, "member")
	p := &RetryParam{Ctx: c, TokenGroup: "auto", ModelName: name, AvoidBaseURLs: map[string]bool{"https://a.example": true}}
	_, _, err = CacheGetRandomSatisfiedChannel(p)
	require.ErrorIs(t, err, dbErr)
	require.Equal(t, 1, queries)
	_, _, err = CacheGetSatisfiedChannelCandidates(p)
	require.ErrorIs(t, err, dbErr)
	require.Equal(t, 2, queries)
}
