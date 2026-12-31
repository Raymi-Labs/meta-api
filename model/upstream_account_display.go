package model

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// UpstreamAccountDisplay contains only the display settings for this snapshot.
// The local site's exchange rate and the upstream's recharge price do not apply.
type UpstreamAccountDisplay struct {
	QuotaDisplayType           string  `json:"quota_display_type"`
	USDExchangeRate            float64 `json:"usd_exchange_rate,omitempty"`
	CustomCurrencySymbol       string  `json:"custom_currency_symbol,omitempty"`
	CustomCurrencyExchangeRate float64 `json:"custom_currency_exchange_rate,omitempty"`
}

func (s upstreamAccountRemoteStatusData) display() *UpstreamAccountDisplay {
	kind, _ := s.QuotaDisplayType.(string)
	kind = strings.ToUpper(strings.TrimSpace(kind))
	if kind == "" && s.DisplayInCurrency == false {
		kind = operation_setting.QuotaDisplayTypeTokens
	}
	d := &UpstreamAccountDisplay{QuotaDisplayType: kind}
	switch kind {
	case operation_setting.QuotaDisplayTypeUSD:
	case operation_setting.QuotaDisplayTypeCNY:
		rate, err := parseUpstreamAccountAmount(s.USDExchangeRate)
		if err != nil || rate <= 0 {
			return nil
		}
		d.USDExchangeRate = rate
	case operation_setting.QuotaDisplayTypeCustom:
		rate, err := parseUpstreamAccountAmount(s.CustomCurrencyExchangeRate)
		if err != nil || rate <= 0 {
			return nil
		}
		symbol, _ := s.CustomCurrencySymbol.(string)
		symbol = strings.TrimSpace(symbol)
		if symbol == "" || utf8.RuneCountInString(symbol) > 16 || strings.IndexFunc(symbol, unicode.IsControl) >= 0 {
			symbol = "¤"
		}
		d.CustomCurrencySymbol = symbol
		d.CustomCurrencyExchangeRate = rate
	case operation_setting.QuotaDisplayTypeTokens:
		if s.QuotaPerUnit <= 0 {
			return nil
		}
	default:
		return nil
	}
	return d
}

func (s *UpstreamAccountSnapshot) display() *UpstreamAccountDisplay {
	var d UpstreamAccountDisplay
	if s.RemoteDisplay == "" || common.UnmarshalJsonStr(s.RemoteDisplay, &d) != nil || d.QuotaDisplayType == "" {
		return nil
	}
	return &d
}

// Old snapshots may predate collection of the remote unit.
func (s *UpstreamAccountSnapshot) quotaPerUnit() float64 {
	if s.RemoteQuotaPerUnit > 0 {
		return s.RemoteQuotaPerUnit
	}
	return common.QuotaPerUnit
}
