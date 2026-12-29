package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/i18n"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestAffinityAutoAndPreferredFallbackWithConcurrencyEnabled(t *testing.T) {
	require.NoError(t, i18n.Init())
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}

	for _, mode := range []string{"auto", "preferred_fallback"} {
		t.Run(mode, func(t *testing.T) {
			db := useControllerCapacityTestDB(t)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			t.Cleanup(func() { _ = sqlDB.Close() })
			require.NoError(t, db.AutoMigrate(&model.Ability{}, &model.User{}, &model.Token{}, &model.Log{}, &model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{}, &model.ModelPermission{}))

			oldLog, oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite, oldMem := constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, common.MemoryCacheEnabled
			constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, common.MemoryCacheEnabled = true, false, false, 1, false, true, true, true
			t.Cleanup(func() {
				constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, common.MemoryCacheEnabled = oldLog, oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite, oldMem
			})

			affinity := operation_setting.GetChannelAffinitySetting()
			concurrency := operation_setting.GetChannelConcurrencySetting()
			oldAffinity, oldConcurrency := *affinity, *concurrency
			t.Setenv("CHANNEL_CONCURRENCY_ENABLED", "")
			concurrency.Enabled = true
			concurrency.AffinityStickyEnabled = true
			concurrency.AffinityWaitMs = 500
			concurrency.WaitTimeoutMs = 1000
			concurrency.DefaultMaxConcurrency = 10
			concurrency.DefaultRpmLimit = 0
			*affinity = operation_setting.ChannelAffinitySetting{
				Enabled:                    true,
				SwitchOnSuccess:            true,
				AutoSessionFallbackEnabled: true,
				DefaultTTLSeconds:          600,
				MaxEntries:                 100,
				Rules: []operation_setting.ChannelAffinityRule{
					{
						Name:              "auto-concurrency-rule-" + mode,
						ModelRegex:        []string{"^affinity-conc-model$"},
						KeySources:        []operation_setting.ChannelAffinityKeySource{{Type: "header", Key: "X-Session-Id"}},
						IncludeRuleName:   true,
						IncludeUsingGroup: true,
					},
				},
			}
			service.ClearChannelAffinityCacheAll()
			t.Cleanup(func() {
				service.ClearChannelAffinityCacheAll()
				*affinity, *concurrency = oldAffinity, oldConcurrency
			})

			oldModel, oldGroup, oldAuto, oldUsable := ratio_setting.ModelRatio2JSONString(), ratio_setting.GroupRatio2JSONString(), setting.AutoGroups2JsonString(), setting.UserUsableGroups2JSONString()
			t.Cleanup(func() {
				require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldModel))
				require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldGroup))
				require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAuto))
				require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
			})
			require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"affinity-conc-model":1}`))
			require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"primary":1,"backup":3}`))
			require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"primary":"","backup":"","auto":""}`))
			require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["primary","backup"]`))

			var backupACalls, backupBCalls atomic.Int32
			mkServer := func(counter *atomic.Int32) *httptest.Server {
				s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					counter.Add(1)
					w.Header().Set("Content-Type", "application/json")
					fmt.Fprint(w, `{"id":"chatcmpl-1","object":"chat.completion","model":"affinity-conc-model","choices":[{"index":0,"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}}`)
				}))
				t.Cleanup(s.Close)
				return s
			}
			srvA := mkServer(&backupACalls)
			srvB := mkServer(&backupBCalls)
			p := int64(1)
			// Only backup group has enabled channels (simulating fallback from primary -> backup).
			for i, url := range []string{srvA.URL, srvB.URL} {
				u := url
				ch := &model.Channel{Id: 997100 + i, Name: fmt.Sprintf("backup-%d", i), Group: "backup", Models: "affinity-conc-model", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "k", BaseURL: &u, AutoBan: common.GetPointer(0), Priority: &p}
				require.NoError(t, db.Create(ch).Error)
				require.NoError(t, db.Create(&model.Ability{Group: "backup", Model: "affinity-conc-model", ChannelId: ch.Id, Enabled: true, Priority: &p, Weight: 1}).Error)
			}
			model.InitChannelCache()

			tokenGroup := "auto"
			autoFallback := false
			if mode == "preferred_fallback" {
				tokenGroup = "primary"
				autoFallback = true
			}
			user := &model.User{Id: 997101, Username: "conc-" + mode, Group: "primary", Role: common.RoleCommonUser, Quota: 1000000, Status: common.UserStatusEnabled}
			token := &model.Token{Id: 997102, UserId: user.Id, Key: "conc-tok-" + mode, Group: tokenGroup, AutoGroupFallback: autoFallback, Status: common.TokenStatusEnabled, RemainQuota: 1000000}
			require.NoError(t, db.Create(user).Error)
			require.NoError(t, db.Create(token).Error)

			r := gin.New()
			r.Use(middleware.RequestFailureLog(), middleware.RouteTag("relay"))
			r.POST("/v1/chat/completions", func(c *gin.Context) {
				require.NoError(t, middleware.SetupContextForToken(c, token))
				common.SetContextKey(c, constant.ContextKeyUserGroup, user.Group)
				common.SetContextKey(c, constant.ContextKeyUserRole, user.Role)
				common.SetContextKey(c, constant.ContextKeyUsingGroup, tokenGroup)
				common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
				c.Set(common.RequestIdKey, c.GetHeader("X-Req-Id"))
			}, middleware.Distribute(), func(c *gin.Context) {
				Relay(c, types.RelayFormatOpenAI)
			})

			sendReq := func(reqID string, sessionID string, specificCh string) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"affinity-conc-model","messages":[{"role":"user","content":"Hello"}]}`))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Req-Id", reqID)
				if sessionID != "" {
					req.Header.Set("X-Session-Id", sessionID)
				}
				if specificCh != "" {
					req.Header.Set("X-Specific", specificCh)
				}
				r.ServeHTTP(w, req)
				return w
			}

			// Turn 1 establishes affinity on whichever backup channel wins.
			w1 := sendReq("req-1-"+mode, "sess-auto-1", "")
			require.Equal(t, 200, w1.Code, w1.Body.String())

			var firstLog model.Log
			require.NoError(t, db.Where("request_id = ?", "req-1-"+mode).First(&firstLog).Error)
			boundID := firstLog.ChannelId
			require.Contains(t, []int{997100, 997101}, boundID)
			require.Equal(t, "backup", firstLog.Group)

			// Turns 2..6 MUST stick to boundID with affinity hit recorded and backup ratio (3) billed.
			for turn := 2; turn <= 6; turn++ {
				reqID := fmt.Sprintf("req-%d-%s", turn, mode)
				w := sendReq(reqID, "sess-auto-1", "")
				require.Equal(t, 200, w.Code, w.Body.String())
				var lg model.Log
				require.NoError(t, db.Where("request_id = ?", reqID).First(&lg).Error)
				require.Equal(t, boundID, lg.ChannelId, "turn %d must stick to bound channel", turn)
				require.Equal(t, "backup", lg.Group)
				var other map[string]interface{}
				require.NoError(t, common.UnmarshalJsonStr(lg.Other, &other))
				require.Equal(t, float64(3), other["group_ratio"])
				adminInfo, _ := other["admin_info"].(map[string]interface{})
				require.Contains(t, adminInfo, "channel_affinity", "turn %d must record affinity hit", turn)
			}
		})
	}
}

func TestAffinitySpecificChannelNotHijackedAndRPMFailFastAndProvisionalConcurrency(t *testing.T) {
	require.NoError(t, i18n.Init())
	service.InitTokenEncoders()
	if service.GetHttpClient() == nil {
		service.InitHttpClient()
	}

	db := useControllerCapacityTestDB(t)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })
	require.NoError(t, db.AutoMigrate(&model.Ability{}, &model.User{}, &model.Token{}, &model.Log{}, &model.ContentSafetyViolation{}, &model.PulseWalletReservation{}, &model.PulseFundingLedger{}, &model.ModelPermission{}))

	oldLog, oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite, oldMem := constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, common.MemoryCacheEnabled
	constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, common.MemoryCacheEnabled = true, false, false, 1, false, true, true, true
	t.Cleanup(func() {
		constant.ErrorLogEnabled, common.RedisEnabled, constant.CountToken, common.RetryTimes, common.BatchUpdateEnabled, common.LogConsumeEnabled, common.UsingSQLite, common.MemoryCacheEnabled = oldLog, oldRedis, oldCount, oldRetry, oldBatch, oldConsume, oldSQLite, oldMem
	})

	affinity := operation_setting.GetChannelAffinitySetting()
	concurrency := operation_setting.GetChannelConcurrencySetting()
	oldAffinity, oldConcurrency := *affinity, *concurrency
	t.Setenv("CHANNEL_CONCURRENCY_ENABLED", "")
	t.Setenv("CHANNEL_RPM_WINDOW_SECONDS", "")
	concurrency.Enabled = true
	concurrency.AffinityStickyEnabled = true
	concurrency.AffinityWaitMs = 2000
	concurrency.WaitTimeoutMs = 3000
	concurrency.RpmWindowSeconds = 60
	concurrency.DefaultMaxConcurrency = 10
	concurrency.DefaultRpmLimit = 0
	*affinity = operation_setting.ChannelAffinitySetting{
		Enabled:                    true,
		SwitchOnSuccess:            true,
		AutoSessionFallbackEnabled: true,
		DefaultTTLSeconds:          600,
		MaxEntries:                 100,
		Rules: []operation_setting.ChannelAffinityRule{
			{
				Name:              "edge-rule",
				ModelRegex:        []string{"^edge-model$"},
				KeySources:        []operation_setting.ChannelAffinityKeySource{{Type: "header", Key: "X-Session-Id"}},
				IncludeRuleName:   true,
				IncludeUsingGroup: true,
			},
		},
	}
	service.ClearChannelAffinityCacheAll()
	t.Cleanup(func() {
		service.ClearChannelAffinityCacheAll()
		*affinity, *concurrency = oldAffinity, oldConcurrency
	})

	oldModel, oldGroup, oldUsable := ratio_setting.ModelRatio2JSONString(), ratio_setting.GroupRatio2JSONString(), setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(oldModel))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldGroup))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
	})
	require.NoError(t, ratio_setting.UpdateModelRatioByJSONString(`{"edge-model":1}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":""}`))

	firstEntered := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	var holdFirst atomic.Bool

	mkSrv := func(id int) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if holdFirst.CompareAndSwap(true, false) {
				firstEntered <- struct{}{}
				select {
				case <-releaseFirst:
				case <-r.Context().Done():
				case <-time.After(10 * time.Second):
				}
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"resp_%d","object":"response","status":"completed","model":"edge-model","output":[{"type":"message","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":10,"output_tokens":5,"total_tokens":15}}`, id)
		}))
		t.Cleanup(s.Close)
		return s
	}
	srvA := mkSrv(997201)
	srvB := mkSrv(997202)
	p := int64(1)
	rpmSetting := `{"max_concurrency":10,"rpm_limit":1}`
	uA, uB := srvA.URL, srvB.URL
	require.NoError(t, db.Create(&model.Channel{Id: 997201, Name: "ch-a", Group: "default", Models: "edge-model", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "k", BaseURL: &uA, AutoBan: common.GetPointer(0), Priority: &p, Setting: &rpmSetting}).Error)
	require.NoError(t, db.Create(&model.Channel{Id: 997202, Name: "ch-b", Group: "default", Models: "edge-model", Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Key: "k", BaseURL: &uB, AutoBan: common.GetPointer(0), Priority: &p}).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: "edge-model", ChannelId: 997201, Enabled: true, Priority: &p, Weight: 1}).Error)
	require.NoError(t, db.Create(&model.Ability{Group: "default", Model: "edge-model", ChannelId: 997202, Enabled: true, Priority: &p, Weight: 1}).Error)
	model.InitChannelCache()

	user := &model.User{Id: 997201, Username: "edge-user", Group: "default", Role: common.RoleRootUser, Quota: 1000000, Status: common.UserStatusEnabled}
	token := &model.Token{Id: 997202, UserId: user.Id, Key: "edge-tok", Group: "default", Status: common.TokenStatusEnabled, RemainQuota: 1000000}
	require.NoError(t, db.Create(user).Error)
	require.NoError(t, db.Create(token).Error)

	r := gin.New()
	r.Use(middleware.RequestFailureLog(), middleware.RouteTag("relay"))
	r.POST("/v1/responses", func(c *gin.Context) {
		var parts []string
		if spec := c.GetHeader("X-Spec-Channel"); spec != "" {
			parts = []string{token.Key, spec}
		}
		require.NoError(t, middleware.SetupContextForToken(c, token, parts...))
		common.SetContextKey(c, constant.ContextKeyUserGroup, user.Group)
		common.SetContextKey(c, constant.ContextKeyUserRole, user.Role)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		common.SetContextKey(c, constant.ContextKeyUserSetting, dto.UserSetting{BillingPreference: "wallet_only"})
		c.Set(common.RequestIdKey, c.GetHeader("X-Req-Id"))
	}, middleware.Distribute(), func(c *gin.Context) {
		Relay(c, types.RelayFormatOpenAIResponses)
	})

	doResponses := func(reqID, body, sessionID, specChannel string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Req-Id", reqID)
		if sessionID != "" {
			req.Header.Set("X-Session-Id", sessionID)
		}
		if specChannel != "" {
			req.Header.Set("X-Spec-Channel", specChannel)
		}
		r.ServeHTTP(w, req)
		return w
	}

	// 1. Pin session to channel #997201 (which has rpm_limit=1) via specific channel first;
	// verify specific_channel_id is honored even when affinity points elsewhere.
	wInit := doResponses("edge-spec-1", `{"model":"edge-model","input":"hello"}`, "sess-rpm", "997201")
	require.Equal(t, 200, wInit.Code, wInit.Body.String())

	// Seed session "sess-rpm" directly to #997201 (whose rpm_limit=1 is now exhausted for ~60s).
	seedCtx, _ := gin.CreateTestContext(httptest.NewRecorder())
	seedCtx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"edge-model"}`))
	seedCtx.Request.Header.Set("X-Session-Id", "sess-rpm")
	common.SetContextKey(seedCtx, constant.ContextKeyTokenId, token.Id)
	_, _ = service.GetPreferredChannelByAffinity(seedCtx, "edge-model", "default")
	service.RecordChannelAffinity(seedCtx, 997201)

	// 2. Explicit specific_channel_id=997202 MUST NOT be hijacked to affinity #997201.
	wSpec := doResponses("edge-spec-2", `{"model":"edge-model","input":"hello"}`, "sess-rpm", "997202")
	require.Equal(t, 200, wSpec.Code, wSpec.Body.String())
	var specLog model.Log
	require.NoError(t, db.Where("request_id = ?", "edge-spec-2").First(&specLog).Error)
	require.Equal(t, 997202, specLog.ChannelId)

	// 3. RPM fail-fast: #997201 has RetryAfter ~60s >> AffinityWaitMs (2000ms),
	// so it must degrade to #997202 quickly (< 500ms) instead of sleeping 2000ms!
	start := time.Now()
	wFast := doResponses("edge-rpm-fast", `{"model":"edge-model","input":"hello"}`, "sess-rpm", "")
	elapsed := time.Since(start)
	require.Equal(t, 200, wFast.Code, wFast.Body.String())
	require.Less(t, elapsed, 1000*time.Millisecond, "RPM retry-after exceeding AffinityWaitMs must fail fast")
	var fastLog model.Log
	require.NoError(t, db.Where("request_id = ?", "edge-rpm-fast").First(&fastLog).Error)
	require.Equal(t, 997202, fastLog.ChannelId)
	var fastOther map[string]interface{}
	require.NoError(t, common.UnmarshalJsonStr(fastLog.Other, &fastOther))
	adminInfo, _ := fastOther["admin_info"].(map[string]interface{})
	miss, _ := adminInfo["channel_affinity_miss"].(map[string]interface{})
	require.Equal(t, service.AffinityDiagCapacityDegraded, miss["reason"])

	// 4. OpenAI Responses previous_response_id chain: edge-spec-2 returned id="resp_997202" on #997202;
	// Turn 2 with previous_response_id="resp_997202" (no session header!) must hit #997202!
	wChain := doResponses("edge-resp-chain", `{"model":"edge-model","previous_response_id":"resp_997202","input":"continue"}`, "", "")
	require.Equal(t, 200, wChain.Code, wChain.Body.String())
	var chainLog model.Log
	require.NoError(t, db.Where("request_id = ?", "edge-resp-chain").First(&chainLog).Error)
	require.Equal(t, 997202, chainLog.ChannelId)
	var chainOther map[string]any
	require.NoError(t, common.UnmarshalJsonStr(chainLog.Other, &chainOther))
	chainAdmin, _ := chainOther["admin_info"].(map[string]any)
	hit, _ := chainAdmin["channel_affinity"].(map[string]any)
	require.Equal(t, service.BuiltInAffinityRuleResponsesChain, hit["rule_name"])

	// 5. Both channels can take traffic. The second request must follow the
	// in-flight request before its response has confirmed the binding.
	noRpm := `{"max_concurrency":10,"rpm_limit":0}`
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 997201).Update("setting", noRpm).Error)
	model.InitChannelCache()

	holdFirst.Store(true)
	firstDone := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		firstDone <- doResponses("edge-prov-1", `{"model":"edge-model","input":"first"}`, "sess-prov-concurrent", "")
	}()
	select {
	case <-firstEntered:
	case w := <-firstDone:
		t.Fatalf("first request did not reach upstream: %d %s", w.Code, w.Body.String())
	case <-time.After(5 * time.Second):
		close(releaseFirst)
		t.Fatal("timed out waiting for first request")
	}
	w2 := doResponses("edge-prov-2", `{"model":"edge-model","input":"second"}`, "sess-prov-concurrent", "")
	close(releaseFirst)
	w1 := <-firstDone
	require.Equal(t, 200, w1.Code, w1.Body.String())
	require.Equal(t, 200, w2.Code, w2.Body.String())

	var log1, log2 model.Log
	require.NoError(t, db.Where("request_id = ?", "edge-prov-1").First(&log1).Error)
	require.NoError(t, db.Where("request_id = ?", "edge-prov-2").First(&log2).Error)
	require.Equal(t, log1.ChannelId, log2.ChannelId, "concurrent Turn-1 sibling must converge via provisional binding")

	// 6. Without a capacity gate both distributors can miss before either
	// request reaches the relay. Force conflicting preselections in that window.
	concurrency.Enabled = false
	missCtx := func() *gin.Context {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(`{"model":"edge-model"}`))
		c.Request.Header.Set("X-Session-Id", "simultaneous-miss")
		common.SetContextKey(c, constant.ContextKeyTokenId, token.Id)
		common.SetContextKey(c, constant.ContextKeyUsingGroup, "default")
		_, found := service.GetPreferredChannelByAffinity(c, "edge-model", "default")
		require.False(t, found)
		return c
	}
	leader, follower, excluded := missCtx(), missCtx(), missCtx()
	require.False(t, service.BindChannelAffinityProvisional(leader, 997202))
	defer service.ReleaseProvisionalChannelAffinity(leader, 0)
	preselected, err := model.CacheGetChannel(997201)
	require.NoError(t, err)
	checkWinner := func(c *gin.Context, exclude []int, want int) {
		require.Nil(t, middleware.SetupContextForSelectedChannel(c, preselected, "edge-model"))
		info := &relaycommon.RelayInfo{OriginModelName: "edge-model", UsingGroup: "default"}
		param := &service.RetryParam{Ctx: c, TokenGroup: "default", ModelName: "edge-model", ExcludeChannels: exclude}
		selected, release, apiErr, _ := selectChannelWithConcurrency(c, info, param)
		require.Nil(t, apiErr)
		require.Nil(t, release)
		require.Equal(t, want, selected.Id)
		require.Equal(t, want, common.GetContextKeyInt(c, constant.ContextKeyChannelId))
		require.Empty(t, common.GetContextKeyString(c, constant.ContextKeyAutoGroup))
	}
	checkWinner(follower, nil, 997202)
	checkWinner(excluded, []int{997202}, 997201)
}
