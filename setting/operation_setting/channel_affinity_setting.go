package operation_setting

import "github.com/QuantumNous/new-api/setting/config"

type ChannelAffinityKeySource struct {
	Type string `json:"type"` // context_int, context_string, gjson, header, prompt_prefix
	Key  string `json:"key,omitempty"`
	Path string `json:"path,omitempty"`
}

type ChannelAffinityRule struct {
	Name             string                     `json:"name"`
	ModelRegex       []string                   `json:"model_regex"`
	PathRegex        []string                   `json:"path_regex"`
	UserAgentInclude []string                   `json:"user_agent_include,omitempty"`
	KeySources       []ChannelAffinityKeySource `json:"key_sources"`

	ValueRegex string `json:"value_regex"`
	TTLSeconds int    `json:"ttl_seconds"`

	SkipRetryOnFailure bool `json:"skip_retry_on_failure"`

	IncludeUsingGroup bool `json:"include_using_group"`
	IncludeRuleName   bool `json:"include_rule_name"`
}

type ChannelAffinitySetting struct {
	Enabled                    bool                  `json:"enabled"`
	SwitchOnSuccess            bool                  `json:"switch_on_success"`
	AutoSessionFallbackEnabled bool                  `json:"auto_session_fallback_enabled"`
	MaxEntries                 int                   `json:"max_entries"`
	DefaultTTLSeconds          int                   `json:"default_ttl_seconds"`
	Rules                      []ChannelAffinityRule `json:"rules"`
}

var channelAffinitySetting = ChannelAffinitySetting{
	Enabled:                    true,
	SwitchOnSuccess:            true,
	AutoSessionFallbackEnabled: true,
	MaxEntries:                 100_000,
	DefaultTTLSeconds:          3600,
	Rules: []ChannelAffinityRule{
		{
			Name:       "codex trace",
			ModelRegex: []string{"^gpt-.*$", "^o[134].*$", "^codex.*$"},
			PathRegex:  []string{"/v1/responses"},
			KeySources: []ChannelAffinityKeySource{
				{Type: "gjson", Path: "prompt_cache_key"},
				{Type: "header", Key: "Session_id"},
				{Type: "gjson", Path: "conversation.id"},
				{Type: "gjson", Path: "conversation"},
				{Type: "prompt_prefix"},
			},
			ValueRegex:         "",
			TTLSeconds:         0,
			SkipRetryOnFailure: true,
			IncludeUsingGroup:  true,
			IncludeRuleName:    true,
			UserAgentInclude:   nil,
		},
		{
			Name:       "claude code trace",
			ModelRegex: []string{"^claude-.*$"},
			PathRegex:  []string{"/v1/messages"},
			KeySources: []ChannelAffinityKeySource{
				{Type: "gjson", Path: "metadata.user_id"},
				{Type: "header", Key: "X-Claude-Code-Session-Id"},
				{Type: "prompt_prefix"},
			},
			ValueRegex:         "",
			TTLSeconds:         0,
			SkipRetryOnFailure: true,
			IncludeUsingGroup:  true,
			IncludeRuleName:    true,
			UserAgentInclude:   nil,
		},
	},
}

func init() {
	config.GlobalConfig.Register("channel_affinity_setting", &channelAffinitySetting)
}

func GetChannelAffinitySetting() *ChannelAffinitySetting {
	return &channelAffinitySetting
}
