package model

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestUpstreamAccountDisplayOptions(t *testing.T) {
	for _, tc := range []struct {
		name  string
		input string
		want  *UpstreamAccountDisplay
	}{
		{"USD ignores price", `{"quota_display_type":"USD","price":7,"usd_exchange_rate":8}`, &UpstreamAccountDisplay{QuotaDisplayType: "USD"}},
		{"CNY string", `{"quota_display_type":" cny ","usd_exchange_rate":"7.3","price":4}`, &UpstreamAccountDisplay{QuotaDisplayType: "CNY", USDExchangeRate: 7.3}},
		{"custom", `{"quota_display_type":"CUSTOM","custom_currency_exchange_rate":5,"custom_currency_symbol":" ⚡ "}`, &UpstreamAccountDisplay{QuotaDisplayType: "CUSTOM", CustomCurrencySymbol: "⚡", CustomCurrencyExchangeRate: 5}},
		{"symbol", `{"quota_display_type":"CUSTOM","custom_currency_exchange_rate":5,"custom_currency_symbol":"a\nb"}`, &UpstreamAccountDisplay{QuotaDisplayType: "CUSTOM", CustomCurrencySymbol: "¤", CustomCurrencyExchangeRate: 5}},
		{"tokens", `{"quota_display_type":"TOKENS","quota_per_unit":1000}`, &UpstreamAccountDisplay{QuotaDisplayType: "TOKENS"}},
		{"legacy tokens", `{"display_in_currency":false,"quota_per_unit":1000}`, &UpstreamAccountDisplay{QuotaDisplayType: "TOKENS"}},
		{"legacy currency", `{"display_in_currency":true,"usd_exchange_rate":7.3}`, nil},
		{"unknown", `{"quota_display_type":"other"}`, nil},
		{"missing", `{"quota_display_type":"CNY","price":7.3}`, nil},
		{"zero", `{"quota_display_type":"CNY","usd_exchange_rate":0}`, nil},
		{"invalid", `{"quota_display_type":"CNY","usd_exchange_rate":{"value":7}}`, nil},
		{"nonfinite", `{"quota_display_type":"CUSTOM","custom_currency_exchange_rate":"NaN"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var status upstreamAccountRemoteStatusData
			require.NoError(t, common.UnmarshalJsonStr(tc.input, &status))
			require.Equal(t, tc.want, status.display())
		})
	}
	require.Nil(t, (&UpstreamAccountSnapshot{RemoteDisplay: "{"}).display())
}

// Uses the same disposable SQLite, MySQL or PostgreSQL setup as discovery tests.
func TestUpstreamAccountDisplayMigrationAndSync(t *testing.T) {
	db := setupUpstreamDiscoveryTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)
	oldUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = oldUnit })

	mux := http.NewServeMux()
	mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"quota_per_unit":1000,"quota_display_type":"CNY","usd_exchange_rate":7.3,"price":2,"unrelated":"private"}}`)
	})
	mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"quota":3208000,"used_quota":12500}}`)
	})
	mux.HandleFunc("/api/subscription/self", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"success":true,"data":{"subscriptions":[{"subscription":{"id":1,"amount_total":10000,"amount_used":2000}}]}}`)
	})
	server := httptest.NewServer(mux)
	defer server.Close()
	saved, err := SaveUpstreamAccount(UpstreamAccount{
		Name: "display", AccountType: UpstreamAccountTypeNewAPI, BaseURL: server.URL,
		UserID: 7, AccessToken: "local-test-token", Enabled: true,
	})
	require.NoError(t, err)
	account, err := getUpstreamAccountByID(saved.Id)
	require.NoError(t, err)
	config := account.remoteObserverConfig()
	signature := upstreamAccountSnapshotSignature(saved.Id)
	legacy := buildUpstreamAccountSnapshot(signature, upstreamAccountSnapshotComboID, config, &upstreamAccountRemoteFetchResult{
		RemoteQuotaPerUnit: 1000, WalletQuota: 3210000, WalletUsedQuota: 10500,
	}, upstreamAccountRemoteSnapshotStatusSuccess, nil)
	legacy.SyncedAt -= 60
	require.NoError(t, db.Migrator().DropColumn(&UpstreamAccountSnapshot{}, "RemoteDisplay"))
	require.False(t, db.Migrator().HasColumn(&UpstreamAccountSnapshot{}, "RemoteDisplay"))
	require.NoError(t, db.Omit("RemoteDisplay").Create(&legacy).Error)
	for i := 0; i < 2; i++ {
		require.NoError(t, db.AutoMigrate(&UpstreamAccountSnapshot{}))
	}
	before, err := GetUpstreamAccountOptions()
	require.NoError(t, err)
	require.Len(t, before, 1)
	require.Nil(t, before[0].RemoteDisplay)
	require.Equal(t, 3210.0, before[0].WalletBalanceUSD)

	synced, err := SyncUpstreamAccount(saved.Id, true)
	require.NoError(t, err)
	require.Equal(t, "ready", synced.Status, synced.ErrorMessage)
	require.Equal(t, 2.0, synced.PeriodUsedUSD)
	accounts, err := GetUpstreamAccountOptions()
	require.NoError(t, err)
	require.Len(t, accounts, 1)
	trend, err := GetUpstreamAccountTrend(saved.Id, legacy.SyncedAt-1, common.GetTimestamp()+1, "day", 0)
	require.NoError(t, err)
	for _, result := range []UpstreamAccountOption{*synced, accounts[0], trend.Account} {
		require.True(t, result.QuotaPerUnitMismatch)
		require.Equal(t, &UpstreamAccountDisplay{QuotaDisplayType: "CNY", USDExchangeRate: 7.3}, result.RemoteDisplay)
		require.Equal(t, 3208.0, result.WalletBalanceUSD)
		require.Equal(t, 12.5, result.WalletUsedTotalUSD)
		require.Equal(t, 8.0, result.SubscriptionRemainingUSD)
		require.Equal(t, 2.0, result.SubscriptionUsedQuotaUSD)
	}
	require.Len(t, trend.Subscriptions, 1)
	require.Equal(t, 8.0, trend.Subscriptions[0].RemainingQuotaUSD)
	require.Len(t, trend.Points, 1)
	require.Equal(t, 2.0, trend.Points[0].PeriodUsedUSD)
	stored, err := getLatestUpstreamAccountSnapshot(signature, upstreamAccountSnapshotComboID)
	require.NoError(t, err)
	require.JSONEq(t, `{"quota_display_type":"CNY","usd_exchange_rate":7.3}`, stored.RemoteDisplay)
	require.EqualValues(t, 3208000, stored.WalletQuota)
	// A failed sync must not replace the last valid snapshot or its display rate.
	server.Close()
	failed, err := SyncUpstreamAccount(saved.Id, true)
	require.NoError(t, err)
	require.Equal(t, "failed", failed.Status)
	require.Equal(t, synced.RemoteDisplay, failed.RemoteDisplay)
	require.Equal(t, synced.WalletBalanceUSD, failed.WalletBalanceUSD)
}

func TestUpstreamAccountDisplayUnitChange(t *testing.T) {
	before := UpstreamAccountSnapshot{RemoteQuotaPerUnit: 1000, WalletUsedQuota: 100}
	after := UpstreamAccountSnapshot{RemoteQuotaPerUnit: 10000, WalletUsedQuota: 1000}
	delta, warnings := upstreamAccountRemoteSnapshotDeltaForConfig(UpstreamAccountRemoteConfig{}, before, after)
	require.Zero(t, delta)
	require.Len(t, warnings, 1)
	require.Equal(t, common.QuotaPerUnit, (&UpstreamAccountSnapshot{}).quotaPerUnit())
	require.Equal(t, -2.5, upstreamAccountQuotaToUSD(-2500, 1000))
}

func TestUpstreamAccountDisplayRequiresActualBalance(t *testing.T) {
	allowUpstreamAccountTestPrivateFetch(t)
	for _, tc := range []struct {
		name    string
		self    string
		missing bool
	}{
		{"missing", `{"success":true,"data":{"used_quota":17}}`, true},
		{"null", `{"success":true,"data":{"quota":null}}`, true},
		{"zero", `{"success":true,"data":{"quota":0}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("/api/status", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, `{"success":true,"data":{"quota_per_unit":1000,"quota_display_type":"USD"}}`)
			})
			mux.HandleFunc("/api/user/self", func(w http.ResponseWriter, r *http.Request) {
				fmt.Fprint(w, tc.self)
			})
			server := httptest.NewServer(mux)
			defer server.Close()
			got, err := fetchUpstreamAccountRemoteObserver(UpstreamAccountRemoteConfig{
				Enabled: true, AccountType: UpstreamAccountTypeNewAPI, BaseURL: server.URL, UserID: 1, AccessToken: "fixture",
			})
			if tc.missing {
				require.ErrorIs(t, err, ErrUpstreamAccountRemoteBalanceInvalid)
				return
			}
			require.NoError(t, err)
			require.Zero(t, got.WalletQuota)
		})
	}
}
