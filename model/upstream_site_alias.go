package model

import (
	"errors"
	"slices"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const UpstreamAccountSiteAliasesOptionKey = "UpstreamAccountSiteAliases"

var (
	ErrUpstreamSiteAliasConflict = errors.New("upstream_account:site_alias_conflict")
	ErrUpstreamSiteAliasTarget   = errors.New("upstream_account:site_alias_target")
	ErrUpstreamSiteAliasLimit    = errors.New("upstream_account:site_alias_limit")
)

type upstreamDiscoverySettings struct {
	ignored []string
	aliases map[string]string // normalized alias host -> monitored host
}

// Read both options together so a site cannot appear between removal from
// the ignore list and assignment of its alias. All writers lock in key order.
func readDiscoverySettings(db *gorm.DB, lock bool) (*upstreamDiscoverySettings, error) {
	keys := []string{UpstreamAccountIgnoredDiscoveryHostsOptionKey, UpstreamAccountSiteAliasesOptionKey}
	if lock {
		defaults := []Option{{Key: keys[0], Value: "[]"}, {Key: keys[1], Value: "{}"}}
		if err := db.Clauses(clause.OnConflict{DoNothing: true}).Create(&defaults).Error; err != nil {
			return nil, err
		}
		db = db.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var options []Option
	if err := db.Where(map[string]any{"key": keys}).Order(clause.OrderByColumn{Column: clause.Column{Name: "key"}}).Find(&options).Error; err != nil {
		return nil, err
	}
	settings := &upstreamDiscoverySettings{ignored: []string{}, aliases: map[string]string{}}
	for _, opt := range options {
		switch opt.Key {
		case UpstreamAccountIgnoredDiscoveryHostsOptionKey:
			hosts, err := parseIgnoredUpstreamDiscoveryHosts(opt.Value)
			if err != nil {
				return nil, err
			}
			settings.ignored = hosts
		case UpstreamAccountSiteAliasesOptionKey:
			if err := common.UnmarshalJsonStr(opt.Value, &settings.aliases); err != nil || settings.aliases == nil {
				return nil, ErrUpstreamAccountDiscoveryHostInvalid
			}
			for alias, target := range settings.aliases {
				a, _, validAlias := discoveryHostKey(alias)
				t, _, validTarget := discoveryHostKey(target)
				if !validAlias || !validTarget || a != alias || t != target || settings.aliases[target] != "" {
					return nil, ErrUpstreamAccountDiscoveryHostInvalid
				}
			}
		}
	}
	return settings, nil
}

func updateDiscoverySettings(change func(*gorm.DB, *upstreamDiscoverySettings) error) error {
	// Serialize cache publication locally. The option locks protect concurrent
	// writers on other replicas, and the initial insert locks SQLite for writes.
	upstreamDiscoveryWriteMu.Lock()
	defer upstreamDiscoveryWriteMu.Unlock()
	var updates []Option
	err := DB.Transaction(func(tx *gorm.DB) error {
		settings, err := readDiscoverySettings(tx, true)
		if err != nil {
			return err
		}
		if err := change(tx, settings); err != nil {
			return err
		}
		ignored, err := common.Marshal(settings.ignored)
		if err != nil {
			return err
		}
		aliases, err := common.Marshal(settings.aliases)
		if err != nil {
			return err
		}
		updates = []Option{
			{Key: UpstreamAccountIgnoredDiscoveryHostsOptionKey, Value: string(ignored)},
			{Key: UpstreamAccountSiteAliasesOptionKey, Value: string(aliases)},
		}
		for _, opt := range updates {
			if err := tx.Model(&opt).Update("value", opt.Value).Error; err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	common.OptionMapRWMutex.Lock()
	defer common.OptionMapRWMutex.Unlock()
	if common.OptionMap == nil {
		common.OptionMap = make(map[string]string)
	}
	for _, opt := range updates {
		common.OptionMap[opt.Key] = opt.Value
	}
	return nil
}

// SetUpstreamSiteAlias affects discovery only. No request or credential is
// forwarded to the alias. Removal checks the expected target to avoid deleting
// another administrator's replacement when a dialog is stale.
func SetUpstreamSiteAlias(rawHost, rawTarget string, remove bool) error {
	host, _, validHost := discoveryHostKey(rawHost)
	target, _, validTarget := discoveryHostKey(rawTarget)
	if !validHost || !validTarget || host == target {
		return ErrUpstreamAccountDiscoveryHostInvalid
	}
	return updateDiscoverySettings(func(tx *gorm.DB, settings *upstreamDiscoverySettings) error {
		existing, linked := settings.aliases[host]
		if linked && existing != target {
			return ErrUpstreamSiteAliasConflict
		}
		if remove {
			delete(settings.aliases, host)
			return nil
		}
		sites, _, err := collectConfiguredUpstreamSites(tx)
		if err != nil {
			return err
		}
		if _, found := sites[target]; !found {
			return ErrUpstreamSiteAliasTarget
		}
		if _, direct := sites[host]; direct || isBuiltInOfficialUpstreamHost(host) || settings.aliases[target] != "" {
			return ErrUpstreamSiteAliasConflict
		}
		for _, otherTarget := range settings.aliases {
			if otherTarget == host {
				return ErrUpstreamSiteAliasConflict
			}
		}
		if !linked && len(settings.aliases) >= 1000 {
			return ErrUpstreamSiteAliasLimit
		}
		settings.aliases[host] = target
		if idx, found := slices.BinarySearch(settings.ignored, host); found {
			settings.ignored = slices.Delete(settings.ignored, idx, idx+1)
		}
		return nil
	})
}
