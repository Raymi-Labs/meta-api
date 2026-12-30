package dto

import "testing"

func TestChannelSettingsValidateChatCompletionsToResponsesMode(t *testing.T) {
	tests := []struct {
		name    string
		mode    ChatCompletionsToResponsesMode
		wantErr bool
		want    ChatCompletionsToResponsesMode
	}{
		{name: "empty defaults to inherit", mode: "", want: ChatCompletionsToResponsesModeInherit},
		{name: "inherit", mode: ChatCompletionsToResponsesModeInherit, want: ChatCompletionsToResponsesModeInherit},
		{name: "enabled", mode: ChatCompletionsToResponsesModeEnabled, want: ChatCompletionsToResponsesModeEnabled},
		{name: "disabled", mode: ChatCompletionsToResponsesModeDisabled, want: ChatCompletionsToResponsesModeDisabled},
		{name: "invalid", mode: "bad", wantErr: true, want: ChatCompletionsToResponsesModeInherit},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setting := ChannelSettings{ChatCompletionsToResponsesMode: tc.mode}
			err := setting.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for mode %q", tc.mode)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for mode %q: %v", tc.mode, err)
			}
			if got := setting.GetChatCompletionsToResponsesMode(); got != tc.want {
				t.Fatalf("mode=%q got=%q want=%q", tc.mode, got, tc.want)
			}
		})
	}
}

func TestChannelSettingsValidateClaudeImageTransportMode(t *testing.T) {
	tests := []struct {
		name    string
		mode    ClaudeImageTransportMode
		wantErr bool
		want    ClaudeImageTransportMode
	}{
		{name: "empty defaults to inherit", mode: "", want: ClaudeImageTransportModeInherit},
		{name: "inherit", mode: ClaudeImageTransportModeInherit, want: ClaudeImageTransportModeInherit},
		{name: "auto", mode: ClaudeImageTransportModeAuto, want: ClaudeImageTransportModeAuto},
		{name: "data", mode: ClaudeImageTransportModeData, want: ClaudeImageTransportModeData},
		{name: "bridge", mode: ClaudeImageTransportModeBridge, want: ClaudeImageTransportModeBridge},
		{name: "invalid", mode: "bad", wantErr: true, want: ClaudeImageTransportModeInherit},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setting := ChannelSettings{ClaudeImageTransportMode: tc.mode}
			err := setting.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for mode %q", tc.mode)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for mode %q: %v", tc.mode, err)
			}
			if got := setting.GetClaudeImageTransportMode(); got != tc.want {
				t.Fatalf("mode=%q got=%q want=%q", tc.mode, got, tc.want)
			}
		})
	}
}

func TestChannelSettingsValidateClaudeThinkingSignatureHealMode(t *testing.T) {
	tests := []struct {
		name    string
		mode    CapabilityMode
		wantErr bool
		want    CapabilityMode
	}{
		{name: "empty defaults to inherit", mode: "", want: CapabilityModeInherit},
		{name: "inherit", mode: CapabilityModeInherit, want: CapabilityModeInherit},
		{name: "enabled", mode: CapabilityModeEnabled, want: CapabilityModeEnabled},
		{name: "disabled", mode: CapabilityModeDisabled, want: CapabilityModeDisabled},
		{name: "invalid", mode: "bad", wantErr: true, want: CapabilityModeInherit},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setting := ChannelSettings{ClaudeThinkingSignatureHealMode: tc.mode}
			err := setting.Validate()
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error for mode %q", tc.mode)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error for mode %q: %v", tc.mode, err)
			}
			if got := setting.GetClaudeThinkingSignatureHealMode(); got != tc.want {
				t.Fatalf("mode=%q got=%q want=%q", tc.mode, got, tc.want)
			}
		})
	}
}

func TestChannelSettingsValidateClientRestriction(t *testing.T) {
	tests := []struct {
		name     string
		settings ChannelSettings
		wantErr  bool
	}{
		{
			name: "allowlist requires at least one client",
			settings: ChannelSettings{
				ClientRestrictionMode:    ClientRestrictionModeAllowlist,
				ClientRestrictionClients: []string{},
			},
			wantErr: true,
		},
		{
			name: "allowlist ignores blank clients",
			settings: ChannelSettings{
				ClientRestrictionMode:    ClientRestrictionModeAllowlist,
				ClientRestrictionClients: []string{"  "},
			},
			wantErr: true,
		},
		{
			name: "allowlist accepts normalized clients",
			settings: ChannelSettings{
				ClientRestrictionMode:    ClientRestrictionModeAllowlist,
				ClientRestrictionClients: []string{" codex-cli ", "codex-cli"},
			},
		},
		{
			name: "blocklist can be empty",
			settings: ChannelSettings{
				ClientRestrictionMode:    ClientRestrictionModeBlocklist,
				ClientRestrictionClients: []string{},
			},
		},
		{
			name: "empty mode can be empty",
			settings: ChannelSettings{
				ClientRestrictionMode:    ClientRestrictionModeNone,
				ClientRestrictionClients: []string{},
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.settings.ValidateClientRestriction()
			if tc.wantErr {
				if err == nil {
					t.Fatal("expected validation error")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected validation error: %v", err)
			}
		})
	}
}

func TestChannelSettingsValidateCRSAutoManage(t *testing.T) {
	if err := (ChannelSettings{CRSAutoManage: true}).Validate(); err == nil {
		t.Fatal("expected site binding validation error")
	}
	if err := (ChannelSettings{CRSSiteID: 6, CRSPlatform: "openai-responses", CRSAutoManage: true}).Validate(); err != nil {
		t.Fatalf("valid CRS settings rejected: %v", err)
	}
}

func TestChannelSettingsValidateRateLimits(t *testing.T) {
	if err := (ChannelSettings{MaxConcurrency: -1}).Validate(); err == nil {
		t.Fatal("expected max_concurrency validation error")
	}
	if err := (ChannelSettings{RpmLimit: -1}).Validate(); err == nil {
		t.Fatal("expected rpm_limit validation error")
	}
	if err := (ChannelSettings{MaxConcurrency: 10, RpmLimit: 120}).Validate(); err != nil {
		t.Fatalf("valid rate limits rejected: %v", err)
	}
}

func TestNormalizeClientRestrictionClients(t *testing.T) {
	got := NormalizeClientRestrictionClients([]string{" codex-cli ", "", "codex-cli", "cursor"})
	want := []string{"codex-cli", "cursor"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}
