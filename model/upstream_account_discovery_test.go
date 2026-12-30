package model

import (
	"fmt"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUpstreamDiscoveryTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	oldDB, oldLogDB := DB, LOG_DB
	oldUsingSQLite, oldUsingPG, oldUsingMySQL := common.UsingSQLite, common.UsingPostgreSQL, common.UsingMySQL
	common.UsingSQLite, common.UsingPostgreSQL, common.UsingMySQL = false, false, false
	common.OptionMapRWMutex.Lock()
	oldMap := common.OptionMap
	common.OptionMap = make(map[string]string)
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() {
		DB, LOG_DB = oldDB, oldLogDB
		common.UsingSQLite, common.UsingPostgreSQL, common.UsingMySQL = oldUsingSQLite, oldUsingPG, oldUsingMySQL
		initCol()
		common.OptionMapRWMutex.Lock()
		common.OptionMap = oldMap
		common.OptionMapRWMutex.Unlock()
	})
	// Run one test per disposable MySQL / PostgreSQL database when a DSN is supplied.
	var db *gorm.DB
	var err error
	if os.Getenv("UPSTREAM_DISCOVERY_TEST_DSN") != "" {
		db, err = chooseDB("UPSTREAM_DISCOVERY_TEST_DSN", false)
	} else {
		common.UsingSQLite = true
		initCol()
		db, err = gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	}
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	if common.UsingSQLite {
		pool.SetMaxOpenConns(1)
	}
	tables, err := db.Migrator().GetTables()
	require.NoError(t, err)
	require.Empty(t, tables, "requires an empty disposable database")
	DB, LOG_DB = db, db
	if err := db.AutoMigrate(
		&Option{},
		&Channel{},
		&UpstreamAccount{},
		&UpstreamAccountSnapshot{},
		&CRSSite{},
		&CPASite{},
	); err != nil {
		t.Fatalf("migrate discovery test db: %v", err)
	}
	return db
}

func strPtr(s string) *string {
	return &s
}

func TestNormalizeUpstreamDiscoveryHost(t *testing.T) {
	tests := []struct {
		input      string
		wantHost   string
		wantScheme string
		wantURL    string
		wantOK     bool
	}{
		{
			input:      "https://API.Relay.Example.com:443/v1/chat/completions",
			wantHost:   "api.relay.example.com",
			wantScheme: "https",
			wantURL:    "https://api.relay.example.com",
			wantOK:     true,
		},
		{
			input:      "http://relay.example.com:80/v1",
			wantHost:   "relay.example.com",
			wantScheme: "http",
			wantURL:    "http://relay.example.com",
			wantOK:     true,
		},
		{
			input:      "http://10.0.0.8:3000/antigravity/v1",
			wantHost:   "10.0.0.8:3000",
			wantScheme: "http",
			wantURL:    "http://10.0.0.8:3000",
			wantOK:     true,
		},
		{
			input:      "relay.example.com:8443",
			wantHost:   "relay.example.com:8443",
			wantScheme: "https",
			wantURL:    "https://relay.example.com:8443",
			wantOK:     true,
		},
		{
			input:      "http://[::1]:3000/v1",
			wantHost:   "[::1]:3000",
			wantScheme: "http",
			wantURL:    "http://[::1]:3000",
			wantOK:     true,
		},
		{input: "", wantOK: false},
		{input: "   ", wantOK: false},
		{input: "glm-coding-plan", wantOK: false},
		{input: "javascript:alert(1)", wantOK: false},
		{input: "ftp://files.example.com", wantOK: false},
		{input: "https://user:pass@relay.example.com", wantOK: false},
		{input: "https://relay.example.com:99999", wantOK: false},
		{input: "/v1/messages", wantOK: false},
		{input: "https://[invalid]:8080", wantOK: false},
		{input: "https://relay.example.com:", wantOK: false},
		{input: "https://Relay.Example.com.:00443/v1", wantHost: "relay.example.com", wantScheme: "https", wantURL: "https://relay.example.com", wantOK: true},
		{input: "http://[2001:0db8::1]:08080/v1", wantHost: "[2001:db8::1]:8080", wantScheme: "http", wantURL: "http://[2001:db8::1]:8080", wantOK: true},
	}

	for _, tc := range tests {
		host, scheme, rootURL, ok := NormalizeUpstreamDiscoveryHost(tc.input)
		if ok != tc.wantOK {
			t.Fatalf("input=%q got ok=%v want %v (host=%q url=%q)", tc.input, ok, tc.wantOK, host, rootURL)
		}
		if !tc.wantOK {
			continue
		}
		if host != tc.wantHost || scheme != tc.wantScheme || rootURL != tc.wantURL {
			t.Fatalf("input=%q got (%q, %q, %q) want (%q, %q, %q)", tc.input, host, scheme, rootURL, tc.wantHost, tc.wantScheme, tc.wantURL)
		}
	}
}

func TestUpstreamDiscoveryIgnorePortAndConcurrentUpdates(t *testing.T) {
	db := setupUpstreamDiscoveryTestDB(t)
	for _, raw := range []string{"http://relay.example.com:443/v1", "https://relay.example.com/v1"} {
		require.NoError(t, db.Create(&Channel{Name: raw, BaseURL: &raw, Key: "secret", Group: "default"}).Error)
	}
	host, err := SetUpstreamDiscoveryIgnored("relay.example.com:443", true)
	require.NoError(t, err)
	require.Equal(t, "relay.example.com:443", host)
	result, err := DiscoverUnconfiguredUpstreamAccounts(nil)
	require.NoError(t, err)
	require.Len(t, result.Items, 1)
	require.Equal(t, "relay.example.com", result.Items[0].Host)
	require.Len(t, result.Ignored, 1)
	require.Equal(t, "http://relay.example.com:443", result.Ignored[0].BaseURL)

	const count = 12
	errs := make(chan error, count+1)
	for i := range count {
		go func() {
			_, err := SetUpstreamDiscoveryIgnored(fmt.Sprintf("site-%d.example.com", i), true)
			errs <- err
		}()
	}
	go func() {
		_, err := SetUpstreamDiscoveryIgnored("relay.example.com:443", false)
		errs <- err
	}()
	for range count + 1 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	hosts, err := GetIgnoredUpstreamDiscoveryHosts()
	require.NoError(t, err)
	require.Len(t, hosts, count)
	require.NotContains(t, hosts, "relay.example.com:443")
	published, err := parseIgnoredUpstreamDiscoveryHosts(common.OptionMap[UpstreamAccountIgnoredDiscoveryHostsOptionKey])
	require.NoError(t, err)
	require.Equal(t, hosts, published)
}

func TestDiscoverUnconfiguredUpstreamAccounts(t *testing.T) {
	db := setupUpstreamDiscoveryTestDB(t)
	fetchSetting := system_setting.GetFetchSetting()
	oldFetch := *fetchSetting
	fetchSetting.EnableSSRFProtection = false
	t.Cleanup(func() { *fetchSetting = oldFetch })

	// 1. Existing monitors across all four monitor types:
	// newapi (enabled), sub2api (disabled - must still count as configured),
	// CRS site, CPA site.
	if err := db.Create(&UpstreamAccount{
		Name:                 "configured-newapi",
		AccountType:          UpstreamAccountTypeNewAPI,
		BaseURL:              "https://monitored.example.com",
		UserID:               1,
		AccessTokenEncrypted: "enc",
		Enabled:              true,
	}).Error; err != nil {
		t.Fatalf("seed monitored newapi: %v", err)
	}
	if err := db.Create(&UpstreamAccount{
		Name:                 "disabled-sub2api",
		AccountType:          UpstreamAccountTypeSub2API,
		BaseURL:              "https://disabled-monitor.example.com/api/v1",
		AccessTokenEncrypted: "enc",
		Enabled:              false,
	}).Error; err != nil {
		t.Fatalf("seed disabled sub2api: %v", err)
	}
	crsSite := &CRSSite{
		Name:              "crs-main",
		Host:              "crs.example.com",
		Scheme:            "https",
		Username:          "admin",
		PasswordEncrypted: "enc",
	}
	if err := db.Create(crsSite).Error; err != nil {
		t.Fatalf("seed crs site: %v", err)
	}
	if err := db.Create(&CPASite{
		Name:                   "cpa-main",
		Host:                   "cpa.example.com:8443",
		Scheme:                 "https",
		ManagementKeyEncrypted: "enc",
	}).Error; err != nil {
		t.Fatalf("seed cpa site: %v", err)
	}

	// 2. Channels covering every inclusion/exclusion rule:
	channels := []Channel{
		// Official empty base_url -> excluded
		{Name: "official-empty", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-1", Status: common.ChannelStatusEnabled, BaseURL: strPtr(""), Group: "default", CreatedBy: 1},
		// Official explicit URL -> excluded
		{Name: "official-explicit", Type: constant.ChannelTypeAnthropic, Key: "sk-secret-2", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://api.anthropic.com"), Group: "default", CreatedBy: 1},
		// Azure official suffix -> excluded
		{Name: "azure-official", Type: constant.ChannelTypeAzure, Key: "sk-secret-3", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://myres.openai.azure.com"), Group: "default", CreatedBy: 1},
		// OpenRouter -> excluded (separate tab)
		{Name: "openrouter", Type: constant.ChannelTypeOpenRouter, Key: "sk-secret-4", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://openrouter.ai/api"), Group: "default", CreatedBy: 1},
		// Already monitored by UpstreamAccount (even with /v1 suffix and uppercase) -> excluded
		{Name: "monitored-ch", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-5", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://MONITORED.EXAMPLE.COM/v1"), Group: "default", CreatedBy: 1},
		// Already monitored by disabled UpstreamAccount -> excluded
		{Name: "disabled-monitored-ch", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-6", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://disabled-monitor.example.com/antigravity"), Group: "default", CreatedBy: 1},
		// Already monitored by CRS site host -> excluded
		{Name: "crs-host-ch", Type: constant.ChannelTypeAnthropic, Key: "sk-secret-7", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://crs.example.com/v1"), Group: "default", CreatedBy: 1},
		// Bound via setting.crs_site_id to existing CRS site (even with another host) -> excluded
		{Name: "crs-bound-ch", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-8", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://crs-alias.example.com/v1"), Setting: strPtr(`{"crs_site_id":1}`), Group: "default", CreatedBy: 1},
		// Already monitored by CPA site host:port -> excluded
		{Name: "cpa-host-ch", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-9", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://cpa.example.com:8443/v1"), Group: "default", CreatedBy: 1},

		// Unconfigured active site A: 3 channels across http/https & different paths + tag
		{Name: "relay-a-openai", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-10", Status: common.ChannelStatusEnabled, BaseURL: strPtr("http://relay-a.example.com/v1"), Group: "vip", Tag: strPtr("主力"), CreatedBy: 1},
		{Name: "relay-a-claude", Type: constant.ChannelTypeAnthropic, Key: "sk-secret-11", Status: common.ChannelStatusEnabled, BaseURL: strPtr("https://relay-a.example.com/claude"), Group: "vip", Tag: strPtr("主力"), CreatedBy: 1},
		{Name: "relay-a-old", Type: constant.ChannelTypeNewAPI, Key: "sk-secret-12", Status: common.ChannelStatusManuallyDisabled, BaseURL: strPtr("https://relay-a.example.com/"), Group: "default", CreatedBy: 2},

		// Unconfigured auto-disabled site B -> still counts as active
		{Name: "relay-b-auto", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-13", Status: common.ChannelStatusAutoDisabled, BaseURL: strPtr("https://www.relay-b.example.com:8080/v1"), Group: "default", CreatedBy: 2},

		// Unconfigured manually-disabled-only site C -> HasActiveChannel=false
		{Name: "relay-c-retired", Type: constant.ChannelTypeOpenAI, Key: "sk-secret-14", Status: common.ChannelStatusManuallyDisabled, BaseURL: strPtr("https://retired.example.com/v1"), Group: "default", CreatedBy: 1},
	}
	for i := range channels {
		if err := db.Create(&channels[i]).Error; err != nil {
			t.Fatalf("seed channel %s: %v", channels[i].Name, err)
		}
	}

	// Global scan
	res, err := DiscoverUnconfiguredUpstreamAccounts(nil)
	if err != nil {
		t.Fatalf("discover failed: %v", err)
	}
	if res.ChannelScope != "all" {
		t.Fatalf("expected scope=all got %q", res.ChannelScope)
	}
	if len(res.Items) != 3 {
		t.Fatalf("expected 3 unconfigured items, got %d: %+v", len(res.Items), res.Items)
	}

	// Order: relay-a (2 enabled) -> relay-b (1 auto-disabled, active) -> retired (0 active)
	if res.Items[0].Host != "relay-a.example.com" ||
		res.Items[0].BaseURL != "https://relay-a.example.com" ||
		res.Items[0].ChannelCount != 3 ||
		res.Items[0].EnabledChannelCount != 2 ||
		res.Items[0].DisabledChannelCount != 1 ||
		!res.Items[0].HasActiveChannel {
		t.Fatalf("unexpected item[0]: %+v", res.Items[0])
	}
	if res.Items[1].Host != "www.relay-b.example.com:8080" ||
		res.Items[1].SuggestedName != "relay-b.example.com:8080" ||
		res.Items[1].AutoDisabledChannelCount != 1 ||
		!res.Items[1].HasActiveChannel {
		t.Fatalf("unexpected item[1]: %+v", res.Items[1])
	}
	if res.Items[2].Host != "retired.example.com" || res.Items[2].HasActiveChannel || res.Items[2].DisabledChannelCount != 1 {
		t.Fatalf("unexpected item[2]: %+v", res.Items[2])
	}

	// Own-scoped scan (ownerID = 2) should only see channels owned by user 2
	owner2 := 2
	scoped, err := DiscoverUnconfiguredUpstreamAccounts(&owner2)
	if err != nil {
		t.Fatalf("scoped discover failed: %v", err)
	}
	if scoped.ChannelScope != "own" || len(scoped.Items) != 2 {
		t.Fatalf("expected own scope with 2 items, got %+v", scoped)
	}
	// For owner 2: relay-b has 1 auto-disabled (active), relay-a only has 1 manually disabled channel owned by user 2
	if scoped.Items[0].Host != "www.relay-b.example.com:8080" || scoped.Items[1].Host != "relay-a.example.com" || scoped.Items[1].ChannelCount != 1 {
		t.Fatalf("unexpected scoped items: %+v", scoped.Items)
	}

	// Ignore relay-a (accepts full URL) & verify idempotency and restore
	host, err := SetUpstreamDiscoveryIgnored("https://RELAY-A.example.com/v1", true)
	require.NoError(t, err)
	require.Equal(t, "relay-a.example.com", host)
	_, err = SetUpstreamDiscoveryIgnored(host, true)
	require.NoError(t, err)
	ignoredHosts, err := GetIgnoredUpstreamDiscoveryHosts()
	require.NoError(t, err)
	require.Equal(t, []string{host}, ignoredHosts)
	_, err = SetUpstreamDiscoveryIgnored("orphan.example.com", true)
	require.NoError(t, err)

	resAfterIgnore, err := DiscoverUnconfiguredUpstreamAccounts(nil)
	if err != nil {
		t.Fatalf("discover after ignore failed: %v", err)
	}
	if len(resAfterIgnore.Items) != 2 || len(resAfterIgnore.Ignored) != 2 {
		t.Fatalf("expected 2 items & 2 ignored, got items=%d ignored=%d", len(resAfterIgnore.Items), len(resAfterIgnore.Ignored))
	}
	if resAfterIgnore.Ignored[0].Host != "relay-a.example.com" || resAfterIgnore.Ignored[1].Host != "orphan.example.com" {
		t.Fatalf("unexpected ignored order: %+v", resAfterIgnore.Ignored)
	}

	// Own-scoped user 2 must NOT see orphan.example.com (prevents leaking global hosts)
	scopedAfterIgnore, err := DiscoverUnconfiguredUpstreamAccounts(&owner2)
	if err != nil {
		t.Fatalf("scoped after ignore failed: %v", err)
	}
	if len(scopedAfterIgnore.Ignored) != 1 || scopedAfterIgnore.Ignored[0].Host != "relay-a.example.com" {
		t.Fatalf("own scope leaked global ignored host: %+v", scopedAfterIgnore.Ignored)
	}

	// Saving an UpstreamAccount for an ignored host automatically clears its ignored state
	if _, err := SaveUpstreamAccount(UpstreamAccount{
		Name:        "relay-a",
		AccountType: UpstreamAccountTypeNewAPI,
		BaseURL:     "https://relay-a.example.com",
		UserID:      9,
		AccessToken: "tok-relay-a",
		Enabled:     true,
	}); err != nil {
		t.Fatalf("save upstream account failed: %v", err)
	}
	remainingIgnored, err := GetIgnoredUpstreamDiscoveryHosts()
	if err != nil {
		t.Fatalf("get ignored hosts failed: %v", err)
	}
	if len(remainingIgnored) != 1 || remainingIgnored[0] != "orphan.example.com" {
		t.Fatalf("expected relay-a cleared from ignored list after save, got %+v", remainingIgnored)
	}

	// Restore orphan host
	_, err = SetUpstreamDiscoveryIgnored("orphan.example.com", false)
	require.NoError(t, err)
	remainingIgnored, err = GetIgnoredUpstreamDiscoveryHosts()
	if err != nil || len(remainingIgnored) != 0 {
		t.Fatalf("restore orphan host failed: %+v err=%v", remainingIgnored, err)
	}

	// Reject invalid host inputs
	if _, err := SetUpstreamDiscoveryIgnored("javascript:alert(1)", true); err == nil {
		t.Fatalf("expected javascript: host to be rejected")
	}
	if _, err := SetUpstreamDiscoveryIgnored("", false); err == nil {
		t.Fatalf("expected empty host to be rejected")
	}
}
