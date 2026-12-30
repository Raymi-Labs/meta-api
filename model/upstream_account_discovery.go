package model

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"golang.org/x/net/idna"
	"gorm.io/gorm"
)

const (
	UpstreamAccountIgnoredDiscoveryHostsOptionKey = "UpstreamAccountIgnoredDiscoveryHosts"
	maxIgnoredUpstreamDiscoveryHosts              = 1000
)

var (
	ErrUpstreamAccountDiscoveryHostInvalid = errors.New("upstream_account:discovery_host_invalid")
	ErrUpstreamAccountDiscoveryIgnoreLimit = errors.New("upstream_account:discovery_ignore_limit")
)

type UpstreamAccountDiscoveryChannel struct {
	Id       int    `json:"id"`
	Name     string `json:"name"`
	Type     int    `json:"type"`
	TypeName string `json:"type_name"`
	Status   int    `json:"status"`
	Group    string `json:"group"`
	Tag      string `json:"tag,omitempty"`
	BaseURL  string `json:"base_url"`
}

type UpstreamAccountDiscoveryCandidate struct {
	Host                     string                            `json:"host"`
	BaseURL                  string                            `json:"base_url"`
	SuggestedName            string                            `json:"suggested_name"`
	SuggestedAccountType     string                            `json:"suggested_account_type"`
	ChannelCount             int                               `json:"channel_count"`
	EnabledChannelCount      int                               `json:"enabled_channel_count"`
	AutoDisabledChannelCount int                               `json:"auto_disabled_channel_count"`
	DisabledChannelCount     int                               `json:"disabled_channel_count"`
	HasActiveChannel         bool                              `json:"has_active_channel"`
	ChannelURLs              []string                          `json:"channel_urls"`
	Channels                 []UpstreamAccountDiscoveryChannel `json:"channels"`
}

type UpstreamAccountDiscoveryResult struct {
	ChannelScope string                              `json:"channel_scope"`
	Items        []UpstreamAccountDiscoveryCandidate `json:"items"`
	Ignored      []UpstreamAccountDiscoveryCandidate `json:"ignored"`
	// Full channel readers only. A host can have multiple monitored accounts.
	ConfiguredSites map[string][]string `json:"configured_sites,omitempty"`
	SiteAliases     map[string]string   `json:"site_aliases,omitempty"`
}

var (
	builtInOfficialUpstreamHostsOnce sync.Once
	builtInOfficialUpstreamHosts     map[string]struct{}
)

var extraBuiltInOfficialUpstreamHosts = []string{
	"openrouter.ai",
	"api.openai.com",
	"api.anthropic.com",
	"generativelanguage.googleapis.com",
	"aiplatform.googleapis.com",
	"vertexai.googleapis.com",
	"api.deepseek.com",
	"api.moonshot.cn",
	"api.moonshot.ai",
	"api.kimi.com",
	"open.bigmodel.cn",
	"api.z.ai",
	"dashscope.aliyuncs.com",
	"dashscope-intl.aliyuncs.com",
	"coding.dashscope.aliyuncs.com",
	"ark.cn-beijing.volces.com",
	"ark.ap-southeast.bytepluses.com",
	"api.minimax.chat",
	"api.minimaxi.com",
	"api.minimax.io",
	"api.x.ai",
	"api.mistral.ai",
	"api.groq.com",
	"api.together.xyz",
	"api.fireworks.ai",
	"api.cerebras.ai",
	"api.sambanova.ai",
	"api.novita.ai",
	"api.perplexity.ai",
	"api.cohere.ai",
	"api.cohere.com",
	"api.siliconflow.cn",
	"api.siliconflow.com",
	"api.stepfun.com",
	"api.baichuan-ai.com",
	"api.lingyiwanwu.com",
	"api.github.com",
	"api.githubcopilot.com",
	"models.inference.ai.azure.com",
	"api.replicate.com",
	"chatgpt.com",
	"localhost:11434",
	"127.0.0.1:11434",
}

var builtInOfficialUpstreamHostSuffixes = []string{
	".openai.azure.com",
	".cognitiveservices.azure.com",
	".services.ai.azure.com",
	".inference.ai.azure.com",
	".googleapis.com",
	".amazonaws.com",
}

func getBuiltInOfficialUpstreamHosts() map[string]struct{} {
	builtInOfficialUpstreamHostsOnce.Do(func() {
		set := make(map[string]struct{}, len(constant.ChannelBaseURLs)+len(extraBuiltInOfficialUpstreamHosts)+8)
		add := func(raw string) {
			if hostKey, _, _, ok := NormalizeUpstreamDiscoveryHost(raw); ok {
				set[hostKey] = struct{}{}
			}
		}
		for _, baseURL := range constant.ChannelBaseURLs {
			add(baseURL)
		}
		for _, special := range constant.ChannelSpecialBases {
			add(special.ClaudeBaseURL)
			add(special.OpenAIBaseURL)
		}
		for _, host := range extraBuiltInOfficialUpstreamHosts {
			add(host)
		}
		builtInOfficialUpstreamHosts = set
	})
	return builtInOfficialUpstreamHosts
}

// NormalizeUpstreamDiscoveryHost extracts a canonical site identity (lowercase
// hostname plus non-default port) and root URL from a channel/account URL or host.
// Only http and https inputs are accepted.
func NormalizeUpstreamDiscoveryHost(raw string) (hostKey string, scheme string, rootURL string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.ContainsAny(trimmed, " \t\r\n") {
		return "", "", "", false
	}
	if !strings.Contains(trimmed, "://") {
		if _, isAlias := constant.ResolveChannelSpecialBase(trimmed); isAlias {
			return "", "", "", false
		}
		trimmed = "https://" + trimmed
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Host == "" || strings.HasSuffix(parsed.Host, ":") {
		return "", "", "", false
	}
	hostname := strings.ToLower(parsed.Hostname())
	if strings.HasPrefix(parsed.Host, "[") {
		ip, err := netip.ParseAddr(hostname)
		if err != nil || !ip.Is6() || ip.Zone() != "" {
			return "", "", "", false
		}
		hostKey = "[" + ip.String() + "]"
	} else {
		hostname, err = idna.Lookup.ToASCII(hostname)
		hostname = strings.TrimSuffix(hostname, ".")
		if err != nil || hostname == "" || len(hostname) > 253 || strings.Contains(hostname, "..") || strings.HasPrefix(hostname, ".") {
			return "", "", "", false
		}
		hostKey = hostname
	}
	if port := parsed.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return "", "", "", false
		}
		if !(parsed.Scheme == "http" && n == 80 || parsed.Scheme == "https" && n == 443) {
			hostKey += ":" + strconv.Itoa(n)
		}
	}
	return hostKey, parsed.Scheme, parsed.Scheme + "://" + hostKey, true
}

// A stored host key has already had its default port removed. An explicit
// :443 therefore belongs to an HTTP endpoint and must survive a second parse.
func discoveryHostKey(raw string) (string, string, bool) {
	raw = strings.TrimSpace(raw)
	if !strings.ContainsAny(raw, "/?#") && strings.HasSuffix(raw, ":443") {
		raw = "http://" + raw
	}
	host, _, root, ok := NormalizeUpstreamDiscoveryHost(raw)
	return host, root, ok
}

func isBuiltInOfficialUpstreamHost(hostKey string) bool {
	if hostKey == "" {
		return false
	}
	officialSet := getBuiltInOfficialUpstreamHosts()
	if _, exists := officialSet[hostKey]; exists {
		return true
	}
	parsed, err := url.Parse("https://" + hostKey)
	if err != nil || parsed == nil {
		return false
	}
	hostname := strings.ToLower(strings.TrimSpace(parsed.Hostname()))
	if hostname == "" {
		return false
	}
	if _, exists := officialSet[hostname]; exists {
		return true
	}
	for _, suffix := range builtInOfficialUpstreamHostSuffixes {
		if strings.HasSuffix(hostname, suffix) {
			return true
		}
	}
	return false
}

func discoverySuggestedNameForHost(hostKey string) string {
	lower := strings.ToLower(hostKey)
	if strings.HasPrefix(lower, "www.") && len(hostKey) > 4 {
		return hostKey[4:]
	}
	return hostKey
}

type discoveryChannelRow struct {
	Id      int     `gorm:"column:id"`
	Name    string  `gorm:"column:name"`
	Type    int     `gorm:"column:type"`
	Status  int     `gorm:"column:status"`
	BaseURL *string `gorm:"column:base_url"`
	Group   string  `gorm:"column:group"`
	Tag     *string `gorm:"column:tag"`
	Setting *string `gorm:"column:setting"`
}

func collectConfiguredUpstreamSites(db *gorm.DB) (map[string][]string, map[int]struct{}, error) {
	configuredHosts := make(map[string][]string)
	existingCRSSiteIDs := make(map[int]struct{})

	add := func(raw, name string) {
		if host, _, _, ok := NormalizeUpstreamDiscoveryHost(raw); ok {
			configuredHosts[host] = append(configuredHosts[host], strings.TrimSpace(name))
		}
	}
	// These tables migrate with the application. A failed read must not
	// classify a monitored site as unconfigured.
	var accounts []struct{ AccountType, BaseURL, Name string }
	if err := db.Model(&UpstreamAccount{}).Select("account_type", "base_url", "name").Find(&accounts).Error; err != nil {
		return nil, nil, err
	}
	for _, account := range accounts {
		if strings.EqualFold(strings.TrimSpace(account.AccountType), UpstreamAccountTypeOpenRouter) {
			add(openRouterAccountBaseURL, account.Name)
		} else {
			add(account.BaseURL, account.Name)
		}
	}
	var crsSites []CRSSite
	if err := db.Select("id", "host", "scheme", "name").Find(&crsSites).Error; err != nil {
		return nil, nil, err
	}
	for _, site := range crsSites {
		existingCRSSiteIDs[site.Id] = struct{}{}
		add(site.BaseURL(), site.Name)
	}
	var cpaSites []CPASite
	if err := db.Select("host", "scheme", "name").Find(&cpaSites).Error; err != nil {
		return nil, nil, err
	}
	for _, site := range cpaSites {
		add(site.BaseURL(), site.Name)
	}
	for host, names := range configuredHosts {
		slices.Sort(names)
		configuredHosts[host] = slices.Compact(names)
	}
	return configuredHosts, existingCRSSiteIDs, nil
}

func parseIgnoredUpstreamDiscoveryHosts(raw string) ([]string, error) {
	hosts := []string{}
	if strings.TrimSpace(raw) == "" {
		return hosts, nil
	}
	if err := common.UnmarshalJsonStr(raw, &hosts); err != nil {
		return nil, fmt.Errorf("load ignored upstream discovery hosts: %w", err)
	}
	for i, entry := range hosts {
		key, _, ok := discoveryHostKey(entry)
		if !ok {
			return nil, ErrUpstreamAccountDiscoveryHostInvalid
		}
		hosts[i] = key
	}
	slices.Sort(hosts)
	return slices.Compact(hosts), nil
}

// Read from the database so other replicas' edits take effect immediately.
func GetIgnoredUpstreamDiscoveryHosts() ([]string, error) {
	var option Option
	if err := DB.Where(Option{Key: UpstreamAccountIgnoredDiscoveryHostsOptionKey}).Limit(1).Find(&option).Error; err != nil {
		return nil, err
	}
	return parseIgnoredUpstreamDiscoveryHosts(option.Value)
}

var upstreamDiscoveryWriteMu sync.Mutex

func SetUpstreamDiscoveryIgnored(rawHost string, ignored bool) (string, error) {
	host, _, ok := discoveryHostKey(rawHost)
	if !ok {
		return "", ErrUpstreamAccountDiscoveryHostInvalid
	}

	err := updateDiscoverySettings(func(tx *gorm.DB, settings *upstreamDiscoverySettings) error {
		idx, found := slices.BinarySearch(settings.ignored, host)
		if found == ignored {
			return nil
		}
		if ignored {
			if _, linked := settings.aliases[host]; linked {
				return ErrUpstreamSiteAliasConflict
			}
			if len(settings.ignored) >= maxIgnoredUpstreamDiscoveryHosts {
				return ErrUpstreamAccountDiscoveryIgnoreLimit
			}
			settings.ignored = slices.Insert(settings.ignored, idx, host)
		} else {
			settings.ignored = slices.Delete(settings.ignored, idx, idx+1)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return host, nil
}

func clearIgnoredDiscoveryHostIfPresent(rawURL string) {
	host, _, _, ok := NormalizeUpstreamDiscoveryHost(rawURL)
	if !ok || !DB.Migrator().HasTable(&Option{}) {
		return
	}
	hosts, err := GetIgnoredUpstreamDiscoveryHosts()
	if err == nil && slices.Contains(hosts, host) {
		_, err = SetUpstreamDiscoveryIgnored(host, false)
	}
	if err != nil {
		// The account was saved. Returning a save error here would invite
		// duplicate creation. Configured hosts still take precedence on reads.
		common.SysError("clear upstream discovery ignore after save: " + err.Error())
	}
}

func discoveryChannelStatusRank(status int) int {
	switch status {
	case common.ChannelStatusEnabled:
		return 0
	case common.ChannelStatusAutoDisabled:
		return 1
	default:
		return 2
	}
}

func sortDiscoveryCandidates(list []UpstreamAccountDiscoveryCandidate) {
	sort.Slice(list, func(i, j int) bool {
		if list[i].HasActiveChannel != list[j].HasActiveChannel {
			return list[i].HasActiveChannel
		}
		if list[i].EnabledChannelCount != list[j].EnabledChannelCount {
			return list[i].EnabledChannelCount > list[j].EnabledChannelCount
		}
		if list[i].AutoDisabledChannelCount != list[j].AutoDisabledChannelCount {
			return list[i].AutoDisabledChannelCount > list[j].AutoDisabledChannelCount
		}
		if list[i].ChannelCount != list[j].ChannelCount {
			return list[i].ChannelCount > list[j].ChannelCount
		}
		return list[i].Host < list[j].Host
	})
}

// DiscoverUnconfiguredUpstreamAccounts scans visible channels and compares their
// custom base URLs against all configured monitors (UpstreamAccount, CRS, CPA).
// ownerID == nil scans all channels; non-nil restricts scanning to created_by = *ownerID.
func DiscoverUnconfiguredUpstreamAccounts(ownerID *int) (*UpstreamAccountDiscoveryResult, error) {
	scope := "all"
	if ownerID != nil {
		scope = "own"
	}
	result := &UpstreamAccountDiscoveryResult{
		ChannelScope: scope,
		Items:        make([]UpstreamAccountDiscoveryCandidate, 0),
		Ignored:      make([]UpstreamAccountDiscoveryCandidate, 0),
	}

	configuredHosts, existingCRSSiteIDs, err := collectConfiguredUpstreamSites(DB)
	if err != nil {
		return nil, err
	}
	settings, err := readDiscoverySettings(DB, false)
	if err != nil {
		return nil, err
	}
	if ownerID == nil {
		result.ConfiguredSites = configuredHosts
		result.SiteAliases = settings.aliases
	}
	// Only direct monitors confer coverage. A stale alias stays removable but
	// cannot hide a channel after the last monitor for its target disappears.
	covered := func(host string) bool {
		_, direct := configuredHosts[host]
		_, linked := configuredHosts[settings.aliases[host]]
		return direct || linked
	}
	ignoredHostsList := settings.ignored
	ignoredHostSet := make(map[string]struct{}, len(ignoredHostsList))
	for _, host := range ignoredHostsList {
		ignoredHostSet[host] = struct{}{}
	}

	query := DB.Model(&Channel{}).
		Select("id", "name", "type", "status", "base_url", "group", "tag", "setting").
		Where("base_url <> ?", "")
	if ownerID != nil {
		query = query.Where("created_by = ?", *ownerID)
	}
	var rows []discoveryChannelRow
	if err := query.Find(&rows).Error; err != nil {
		return nil, err
	}

	type candidateBuilder struct {
		candidate UpstreamAccountDiscoveryCandidate
		urlSet    map[string]struct{}
		scheme    string
	}
	builders := make(map[string]*candidateBuilder)

	for _, row := range rows {
		if row.BaseURL == nil {
			continue
		}
		rawBaseURL := strings.TrimSpace(*row.BaseURL)
		if rawBaseURL == "" {
			continue
		}
		// Skip channels already explicitly bound to an existing CRS site.
		if row.Setting != nil && strings.TrimSpace(*row.Setting) != "" {
			var settings dto.ChannelSettings
			if common.UnmarshalJsonStr(*row.Setting, &settings) == nil && settings.CRSSiteID > 0 {
				if _, exists := existingCRSSiteIDs[settings.CRSSiteID]; exists {
					continue
				}
			}
		}

		hostKey, scheme, rootURL, ok := NormalizeUpstreamDiscoveryHost(rawBaseURL)
		if !ok {
			continue
		}
		if isBuiltInOfficialUpstreamHost(hostKey) {
			continue
		}
		if covered(hostKey) {
			continue
		}

		builder, exists := builders[hostKey]
		if !exists {
			builder = &candidateBuilder{
				candidate: UpstreamAccountDiscoveryCandidate{
					Host:                 hostKey,
					BaseURL:              rootURL,
					SuggestedName:        discoverySuggestedNameForHost(hostKey),
					SuggestedAccountType: UpstreamAccountTypeNewAPI,
					ChannelURLs:          make([]string, 0, 2),
					Channels:             make([]UpstreamAccountDiscoveryChannel, 0, 2),
				},
				urlSet: make(map[string]struct{}),
				scheme: scheme,
			}
			builders[hostKey] = builder
		} else if builder.scheme == "http" && scheme == "https" {
			builder.scheme = "https"
			builder.candidate.BaseURL = rootURL
		}

		builder.candidate.ChannelCount++
		switch row.Status {
		case common.ChannelStatusEnabled:
			builder.candidate.EnabledChannelCount++
		case common.ChannelStatusAutoDisabled:
			builder.candidate.AutoDisabledChannelCount++
		default:
			builder.candidate.DisabledChannelCount++
		}
		builder.candidate.HasActiveChannel = builder.candidate.EnabledChannelCount > 0 || builder.candidate.AutoDisabledChannelCount > 0

		// Never return URL query parameters or fragments in either summary.
		cleanedRawURL, _, _ := strings.Cut(rawBaseURL, "?")
		cleanedRawURL, _, _ = strings.Cut(cleanedRawURL, "#")
		cleanedRawURL = strings.TrimRight(cleanedRawURL, "/")
		if _, dupURL := builder.urlSet[cleanedRawURL]; !dupURL {
			builder.urlSet[cleanedRawURL] = struct{}{}
			builder.candidate.ChannelURLs = append(builder.candidate.ChannelURLs, cleanedRawURL)
		}

		tag := ""
		if row.Tag != nil {
			tag = strings.TrimSpace(*row.Tag)
		}
		builder.candidate.Channels = append(builder.candidate.Channels, UpstreamAccountDiscoveryChannel{
			Id:       row.Id,
			Name:     strings.TrimSpace(row.Name),
			Type:     row.Type,
			TypeName: constant.GetChannelTypeName(row.Type),
			Status:   row.Status,
			Group:    strings.TrimSpace(row.Group),
			Tag:      tag,
			BaseURL:  cleanedRawURL,
		})
	}

	seenIgnored := make(map[string]struct{}, len(ignoredHostSet))
	for hostKey, builder := range builders {
		sort.Strings(builder.candidate.ChannelURLs)
		sort.Slice(builder.candidate.Channels, func(i, j int) bool {
			li, lj := builder.candidate.Channels[i], builder.candidate.Channels[j]
			ri, rj := discoveryChannelStatusRank(li.Status), discoveryChannelStatusRank(lj.Status)
			if ri != rj {
				return ri < rj
			}
			if li.Name != lj.Name {
				return li.Name < lj.Name
			}
			return li.Id < lj.Id
		})
		if _, ignored := ignoredHostSet[hostKey]; ignored {
			seenIgnored[hostKey] = struct{}{}
			result.Ignored = append(result.Ignored, builder.candidate)
		} else {
			result.Items = append(result.Items, builder.candidate)
		}
	}

	// Global channel readers also see orphaned ignored hosts (channels removed later)
	// so they can clean up or restore old ignore entries. Own-scoped readers only see
	// ignored entries that match their own visible channels to avoid cross-owner leakage.
	if ownerID == nil {
		for _, hostKey := range ignoredHostsList {
			if _, alreadyAdded := seenIgnored[hostKey]; alreadyAdded {
				continue
			}
			if covered(hostKey) {
				continue
			}
			_, rootURL, ok := discoveryHostKey(hostKey)
			if !ok {
				continue
			}
			result.Ignored = append(result.Ignored, UpstreamAccountDiscoveryCandidate{
				Host:                 hostKey,
				BaseURL:              rootURL,
				SuggestedName:        discoverySuggestedNameForHost(hostKey),
				SuggestedAccountType: UpstreamAccountTypeNewAPI,
				ChannelURLs:          []string{},
				Channels:             []UpstreamAccountDiscoveryChannel{},
			})
		}
	}

	sortDiscoveryCandidates(result.Items)
	sortDiscoveryCandidates(result.Ignored)
	return result, nil
}
