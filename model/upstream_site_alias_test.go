package model

import (
	"fmt"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestUpstreamSiteAliasLifecycle(t *testing.T) {
	db := setupUpstreamDiscoveryTestDB(t)
	const host = "192.0.2.10:56854"
	const target = "panel.example.com"
	for _, raw := range []string{"http://" + host + "/v1", "https://" + host + "/v2", "http://192.0.2.10:56855"} {
		require.NoError(t, db.Create(&Channel{Name: "relay", BaseURL: &raw, Key: "fixture", CreatedBy: 7, Group: "default"}).Error)
	}
	a := UpstreamAccount{Name: "one", AccountType: UpstreamAccountTypeNewAPI, BaseURL: "https://PANEL.example.com:443/v1", AccessTokenEncrypted: "enc"}
	b := UpstreamAccount{Name: "two", AccountType: UpstreamAccountTypeSub2API, BaseURL: "https://panel.example.com/api", AccessTokenEncrypted: "enc"}
	require.NoError(t, db.Create(&a).Error)
	require.NoError(t, db.Create(&b).Error)
	require.NoError(t, db.Model(&b).Update("enabled", false).Error)
	_, err := SetUpstreamDiscoveryIgnored(host, true)
	require.NoError(t, err)
	require.NoError(t, SetUpstreamSiteAlias("http://192.0.2.10:056854/v1?key=discard#secret", "PANEL.example.com.", false))
	require.NoError(t, SetUpstreamSiteAlias(host, target, false))
	got, err := DiscoverUnconfiguredUpstreamAccounts(nil)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{target: {"one", "two"}}, got.ConfiguredSites)
	require.Equal(t, map[string]string{host: target}, got.SiteAliases)
	require.Empty(t, got.Ignored)
	require.Len(t, got.Items, 1)
	require.Equal(t, "192.0.2.10:56855", got.Items[0].Host)
	require.NotContains(t, common.OptionMap[UpstreamAccountSiteAliasesOptionKey], "discard")
	_, err = SetUpstreamDiscoveryIgnored(host, true)
	require.ErrorIs(t, err, ErrUpstreamSiteAliasConflict)

	owner := 7
	own, err := DiscoverUnconfiguredUpstreamAccounts(&owner)
	require.NoError(t, err)
	require.Len(t, own.Items, 1)
	require.Nil(t, own.ConfiguredSites)
	require.Nil(t, own.SiteAliases)

	require.NoError(t, SetUpstreamSiteAlias(host, target, true))
	got, err = DiscoverUnconfiguredUpstreamAccounts(nil)
	require.NoError(t, err)
	require.Len(t, got.Items, 2)
	require.Equal(t, 2, got.Items[0].ChannelCount)
	require.NoError(t, SetUpstreamSiteAlias(host, target, false))
	require.NoError(t, db.Delete(&a).Error)
	got, err = DiscoverUnconfiguredUpstreamAccounts(nil)
	require.NoError(t, err)
	require.Len(t, got.Items, 1, "disabled second account still covers the host")
	require.NoError(t, db.Delete(&b).Error)
	got, err = DiscoverUnconfiguredUpstreamAccounts(nil)
	require.NoError(t, err)
	require.Len(t, got.Items, 2, "loss of last monitor makes the alias inactive")
	require.Equal(t, target, got.SiteAliases[host])
	require.Empty(t, got.ConfiguredSites)
	require.NoError(t, SetUpstreamSiteAlias(host, target, true))
}

func TestUpstreamSiteAliasValidationAndConcurrency(t *testing.T) {
	db := setupUpstreamDiscoveryTestDB(t)
	const first, second = "crs.example.com", "cpa.example.com:8443"
	require.NoError(t, db.Create(&CRSSite{Name: "crs", Host: first, Scheme: "https", Username: "admin", PasswordEncrypted: "enc"}).Error)
	require.NoError(t, db.Create(&CPASite{Name: "cpa", Host: second, Scheme: "https", ManagementKeyEncrypted: "enc"}).Error)
	for _, raw := range []string{"", "ftp://a.example", "https://user@example.com", "host:0", "https://CRS.example.com:443/path"} {
		require.ErrorIs(t, SetUpstreamSiteAlias(raw, first, false), ErrUpstreamAccountDiscoveryHostInvalid)
	}
	require.ErrorIs(t, SetUpstreamSiteAlias(first, second, false), ErrUpstreamSiteAliasConflict)
	require.ErrorIs(t, SetUpstreamSiteAlias("api.openai.com", first, false), ErrUpstreamSiteAliasConflict)
	require.ErrorIs(t, SetUpstreamSiteAlias("relay.example", "missing.example", false), ErrUpstreamSiteAliasTarget)
	require.NoError(t, SetUpstreamSiteAlias("http://relay.example:443/v1", first, false))
	require.ErrorIs(t, SetUpstreamSiteAlias("relay.example:443", second, false), ErrUpstreamSiteAliasConflict)
	require.ErrorIs(t, SetUpstreamSiteAlias("relay.example:443", second, true), ErrUpstreamSiteAliasConflict)
	require.ErrorIs(t, SetUpstreamSiteAlias("chain.example", "relay.example:443", false), ErrUpstreamSiteAliasTarget)
	require.NoError(t, SetUpstreamSiteAlias("https://relay.example:443", second, false))
	const count = 8
	errs := make(chan error, count)
	for i := range count {
		go func() { errs <- SetUpstreamSiteAlias(fmt.Sprintf("site-%d.example", i), first, false) }()
	}
	for range count {
		require.NoError(t, <-errs)
	}
	got, err := DiscoverUnconfiguredUpstreamAccounts(nil)
	require.NoError(t, err)
	require.Len(t, got.SiteAliases, count+2)
	require.Equal(t, first, got.SiteAliases["relay.example:443"])
	require.Equal(t, second, got.SiteAliases["relay.example"])
	// A corrupt option must never turn monitored addresses into candidates or
	// be silently replaced by another administrator's edit.
	opt := Option{Key: UpstreamAccountSiteAliasesOptionKey}
	for _, raw := range []string{"null", "[]", "{", `{"a":"b","b":"a"}`, `{"a":"https://b/path?private"}`} {
		require.NoError(t, db.Model(&opt).Update("value", raw).Error)
		_, err = DiscoverUnconfiguredUpstreamAccounts(nil)
		require.Error(t, err)
		require.Error(t, SetUpstreamSiteAlias("another.example", first, false))
		require.NoError(t, db.First(&opt).Error)
		require.Equal(t, raw, opt.Value)
	}
}
