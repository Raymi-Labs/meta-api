package controller

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupUpstreamAccountControllerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	oldDB, oldLogDB := model.DB, model.LOG_DB
	oldMap := common.OptionMap
	model.DB, model.LOG_DB = db, db
	common.OptionMapRWMutex.Lock()
	common.OptionMap = make(map[string]string)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLogDB
		common.OptionMapRWMutex.Lock()
		common.OptionMap = oldMap
		common.OptionMapRWMutex.Unlock()
	})
	if err := db.AutoMigrate(&model.Option{}, &model.Channel{}, &model.UpstreamAccount{}, &model.UpstreamAccountSnapshot{}, &model.CRSSite{}, &model.CPASite{}); err != nil {
		t.Fatalf("migrate controller test db: %v", err)
	}
	return db
}

func upstreamAccountControllerRequest(t *testing.T, handler gin.HandlerFunc, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(method, path, strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	handler(ctx)
	return recorder
}

func TestUpstreamAccountSettingsControllerValidation(t *testing.T) {
	setupUpstreamAccountControllerTestDB(t)
	response := upstreamAccountControllerRequest(t, GetUpstreamAccountSettings, http.MethodGet, "/api/upstream_accounts/settings", "")
	if !strings.Contains(response.Body.String(), `"success":true`) || !strings.Contains(response.Body.String(), `"default_balance_alert_threshold_usd":50`) {
		t.Fatalf("unexpected default settings response: %s", response.Body.String())
	}
	for _, body := range []string{"{}", `{"default_balance_alert_threshold_usd":null}`, `{"default_balance_alert_threshold_usd":"12"}`, `{"default_balance_alert_threshold_usd":1e999}`, `{"default_balance_alert_threshold_usd":12} trailing`} {
		response = upstreamAccountControllerRequest(t, UpdateUpstreamAccountSettings, http.MethodPut, "/api/upstream_accounts/settings", body)
		if !strings.Contains(response.Body.String(), `"success":false`) {
			t.Fatalf("invalid settings request must be rejected: body=%s response=%s", body, response.Body.String())
		}
	}
	response = upstreamAccountControllerRequest(t, UpdateUpstreamAccountSettings, http.MethodPut, "/api/upstream_accounts/settings", `{"default_balance_alert_threshold_usd":-1}`)
	if !strings.Contains(response.Body.String(), `"success":false`) || !strings.Contains(response.Body.String(), "余额警戒线必须为不小于 0 的有效数字") {
		t.Fatalf("negative threshold was not rejected: %s", response.Body.String())
	}
	for _, body := range []string{`{"default_balance_alert_threshold_usd":-1}`, `{"default_balance_alert_threshold_usd":1000000001}`} {
		response = upstreamAccountControllerRequest(t, UpdateUpstreamAccountSettings, http.MethodPut, "/api/upstream_accounts/settings", body)
		if !strings.Contains(response.Body.String(), `"success":false`) {
			t.Fatalf("out-of-range threshold must be rejected: body=%s response=%s", body, response.Body.String())
		}
	}
	response = upstreamAccountControllerRequest(t, UpdateUpstreamAccountSettings, http.MethodPut, "/api/upstream_accounts/settings", `{"default_balance_alert_threshold_usd":-0}`)
	if !strings.Contains(response.Body.String(), `"success":true`) || !strings.Contains(response.Body.String(), `"default_balance_alert_threshold_usd":0`) {
		t.Fatalf("negative zero threshold was not normalized: %s", response.Body.String())
	}
}

func TestSaveUpstreamAccountControllerPreservesOmittedAndClearsExplicitFields(t *testing.T) {
	setupUpstreamAccountControllerTestDB(t)
	fetchSetting := system_setting.GetFetchSetting()
	oldFetchSetting := *fetchSetting
	fetchSetting.EnableSSRFProtection = false
	t.Cleanup(func() { *fetchSetting = oldFetchSetting })
	create := `{"name":"primary","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"access_token":"controller-token","enabled":true,"group_name":" Production ","balance_alert_threshold_usd":15.25}`
	response := upstreamAccountControllerRequest(t, SaveUpstreamAccount, http.MethodPost, "/api/upstream_accounts", create)
	var created struct {
		Success bool                        `json:"success"`
		Data    model.UpstreamAccountOption `json:"data"`
	}
	if err := common.Unmarshal(response.Body.Bytes(), &created); err != nil || !created.Success || created.Data.Id == 0 {
		t.Fatalf("create account response=%s err=%v", response.Body.String(), err)
	}
	if created.Data.GroupName != "Production" || created.Data.BalanceAlertThresholdUSD == nil || *created.Data.BalanceAlertThresholdUSD != 15.25 {
		t.Fatalf("unexpected created metadata: %+v", created.Data)
	}

	path := "/api/upstream_accounts/" + strconv.Itoa(created.Data.Id)
	ctx, recorder := upstreamAccountUpdateContext(t, path, `{"name":"primary-negative-zero","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"enabled":true,"balance_alert_threshold_usd":-0}`)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(created.Data.Id)}}
	SaveUpstreamAccount(ctx)
	var negativeZero struct {
		Success bool                        `json:"success"`
		Data    model.UpstreamAccountOption `json:"data"`
	}
	if err := common.Unmarshal(recorder.Body.Bytes(), &negativeZero); err != nil || !negativeZero.Success || negativeZero.Data.BalanceAlertThresholdUSD == nil || *negativeZero.Data.BalanceAlertThresholdUSD != 0 {
		t.Fatalf("negative zero account threshold was not normalized: response=%s err=%v", recorder.Body.String(), err)
	}
	if math.Signbit(*negativeZero.Data.BalanceAlertThresholdUSD) {
		t.Fatalf("negative zero sign was retained: %+v", negativeZero.Data.BalanceAlertThresholdUSD)
	}
	metadataUpdate := `{"name":"primary-reassigned","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"enabled":true,"group_name":" Staging ","balance_alert_threshold_usd":0}`
	ctx, recorder = upstreamAccountUpdateContext(t, path, metadataUpdate)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(created.Data.Id)}}
	SaveUpstreamAccount(ctx)
	var metadataUpdated struct {
		Success bool                        `json:"success"`
		Data    model.UpstreamAccountOption `json:"data"`
	}
	if err := common.Unmarshal(recorder.Body.Bytes(), &metadataUpdated); err != nil || !metadataUpdated.Success {
		t.Fatalf("metadata update response=%s err=%v", recorder.Body.String(), err)
	}
	if metadataUpdated.Data.GroupName != "Staging" || metadataUpdated.Data.BalanceAlertThresholdUSD == nil || *metadataUpdated.Data.BalanceAlertThresholdUSD != 0 {
		t.Fatalf("metadata update failed: %+v", metadataUpdated.Data)
	}

	legacyUpdate := `{"name":"primary-updated","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"enabled":true}`
	ctx, recorder = upstreamAccountUpdateContext(t, path, legacyUpdate)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(created.Data.Id)}}
	SaveUpstreamAccount(ctx)
	var updated struct {
		Success bool                        `json:"success"`
		Data    model.UpstreamAccountOption `json:"data"`
	}
	if err := common.Unmarshal(recorder.Body.Bytes(), &updated); err != nil || !updated.Success {
		t.Fatalf("legacy update response=%s err=%v", recorder.Body.String(), err)
	}
	if updated.Data.GroupName != "Staging" || updated.Data.BalanceAlertThresholdUSD == nil || *updated.Data.BalanceAlertThresholdUSD != 0 {
		t.Fatalf("legacy edit erased alert metadata: %+v", updated.Data)
	}

	clear := `{"name":"primary-cleared","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"enabled":true,"group_name":"","balance_alert_threshold_usd":null}`
	ctx, recorder = upstreamAccountUpdateContext(t, path, clear)
	ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(created.Data.Id)}}
	SaveUpstreamAccount(ctx)
	if err := common.Unmarshal(recorder.Body.Bytes(), &updated); err != nil || !updated.Success {
		t.Fatalf("explicit clear response=%s err=%v", recorder.Body.String(), err)
	}
	if updated.Data.GroupName != "" || updated.Data.BalanceAlertThresholdUSD != nil {
		t.Fatalf("explicit clear was not applied: %+v", updated.Data)
	}

	for _, body := range []string{
		`{"name":`,
		`{"name":"invalid-group","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"enabled":true,"group_name":"` + strings.Repeat("界", 65) + `"}`,
		`{"name":"invalid-threshold","account_type":"newapi","base_url":"https://api.example.com","user_id":7,"enabled":true,"balance_alert_threshold_usd":-1}`,
	} {
		ctx, recorder = upstreamAccountUpdateContext(t, path, body)
		ctx.Params = gin.Params{{Key: "id", Value: strconv.Itoa(created.Data.Id)}}
		SaveUpstreamAccount(ctx)
		if !strings.Contains(recorder.Body.String(), `"success":false`) {
			t.Fatalf("invalid account update was accepted: body=%s response=%s", body, recorder.Body.String())
		}
	}
}

func upstreamAccountUpdateContext(t *testing.T, path, body string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	return ctx, recorder
}

func TestUnconfiguredUpstreamAccountDiscoveryController(t *testing.T) {
	db := setupUpstreamAccountControllerTestDB(t)
	baseURL := "https://new-relay.example.com/v1?api_key=query-secret#fragment-secret"
	ch := &model.Channel{
		Name:    "new-relay-openai",
		Type:    1,
		Key:     "sk-secret-do-not-leak",
		Status:  common.ChannelStatusEnabled,
		BaseURL: &baseURL,
		Group:   "default",
	}
	if err := db.Create(ch).Error; err != nil {
		t.Fatalf("seed channel: %v", err)
	}

	resp := upstreamAccountControllerRequest(t, GetUnconfiguredUpstreamAccounts, http.MethodGet, "/api/upstream_accounts/unconfigured", "")
	for _, secret := range []string{"sk-secret-do-not-leak", "query-secret", "fragment-secret"} {
		if strings.Contains(resp.Body.String(), secret) {
			t.Fatalf("discovery endpoint leaked channel secret: %s", resp.Body.String())
		}
	}
	var discovered struct {
		Success bool                                 `json:"success"`
		Data    model.UpstreamAccountDiscoveryResult `json:"data"`
	}
	if err := common.Unmarshal(resp.Body.Bytes(), &discovered); err != nil || !discovered.Success || len(discovered.Data.Items) != 1 {
		t.Fatalf("unexpected discovery response: %s err=%v", resp.Body.String(), err)
	}
	if discovered.Data.Items[0].Host != "new-relay.example.com" || discovered.Data.Items[0].BaseURL != "https://new-relay.example.com" {
		t.Fatalf("unexpected candidate: %+v", discovered.Data.Items[0])
	}

	// Invalid ignore / restore payloads rejected
	for _, body := range []string{"{", "{}", `{"host":""}`, `{"host":"javascript:alert(1)"}`} {
		badIgnore := upstreamAccountControllerRequest(t, IgnoreUnconfiguredUpstreamHost, http.MethodPost, "/api/upstream_accounts/unconfigured/ignore", body)
		if !strings.Contains(badIgnore.Body.String(), `"success":false`) {
			t.Fatalf("expected invalid ignore rejected for body=%s got %s", body, badIgnore.Body.String())
		}
		badRestore := upstreamAccountControllerRequest(t, RestoreUnconfiguredUpstreamHost, http.MethodPost, "/api/upstream_accounts/unconfigured/restore", body)
		if !strings.Contains(badRestore.Body.String(), `"success":false`) {
			t.Fatalf("expected invalid restore rejected for body=%s got %s", body, badRestore.Body.String())
		}
	}

	// Ignore and restore round-trip
	ignoreResp := upstreamAccountControllerRequest(t, IgnoreUnconfiguredUpstreamHost, http.MethodPost, "/api/upstream_accounts/unconfigured/ignore", `{"host":"https://new-relay.example.com/v1"}`)
	if !strings.Contains(ignoreResp.Body.String(), `"success":true`) || !strings.Contains(ignoreResp.Body.String(), `"new-relay.example.com"`) {
		t.Fatalf("unexpected ignore response: %s", ignoreResp.Body.String())
	}
	afterIgnore := upstreamAccountControllerRequest(t, GetUnconfiguredUpstreamAccounts, http.MethodGet, "/api/upstream_accounts/unconfigured", "")
	if err := common.Unmarshal(afterIgnore.Body.Bytes(), &discovered); err != nil || !discovered.Success || len(discovered.Data.Items) != 0 || len(discovered.Data.Ignored) != 1 {
		t.Fatalf("expected moved to ignored: %s err=%v", afterIgnore.Body.String(), err)
	}

	restoreResp := upstreamAccountControllerRequest(t, RestoreUnconfiguredUpstreamHost, http.MethodPost, "/api/upstream_accounts/unconfigured/restore", `{"host":"new-relay.example.com"}`)
	if !strings.Contains(restoreResp.Body.String(), `"success":true`) {
		t.Fatalf("unexpected restore response: %s", restoreResp.Body.String())
	}
	afterRestore := upstreamAccountControllerRequest(t, GetUnconfiguredUpstreamAccounts, http.MethodGet, "/api/upstream_accounts/unconfigured", "")
	if err := common.Unmarshal(afterRestore.Body.Bytes(), &discovered); err != nil || !discovered.Success || len(discovered.Data.Items) != 1 || len(discovered.Data.Ignored) != 0 {
		t.Fatalf("expected restored to items: %s err=%v", afterRestore.Body.String(), err)
	}
}

func TestUpstreamSiteAliasRefusesGenericOptionWrites(t *testing.T) {
	setupUpstreamAccountControllerTestDB(t)
	body := `{"key":"UpstreamAccountSiteAliases","value":"{}"}`
	response := upstreamAccountControllerRequest(t, UpdateOption, http.MethodPut, "/api/option/", body)
	if !strings.Contains(response.Body.String(), `"success":false`) || !strings.Contains(response.Body.String(), "站点别名") {
		t.Fatalf("generic option update must not bypass alias validation: %s", response.Body.String())
	}
}
