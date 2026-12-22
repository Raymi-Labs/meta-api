package operation_setting

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestValidatePayMethodsJSON(t *testing.T) {
	validCases := []string{
		`[]`,
		`[{"name":"支付宝","type":"alipay"}]`,
		`[{"name":"USDT / TRC20","type":"usdt.trc20","color":"#26A17B","min_topup":"5","min_money":"36.50","min_crypto_amount":"5"}]`,
		`[{"name":"USDC / Base","type":"usdc.base","min_topup":"0","min_money":"0","min_crypto_amount":"0"}]`,
		`[{"name":"USDT / Solana","type":"usdt.solana","min_crypto_amount":"2.5"}]`,
	}
	for _, raw := range validCases {
		parsed, err := ValidatePayMethodsJSON(raw)
		require.NoError(t, err, raw)
		require.NotNil(t, parsed)
	}

	invalidCases := []string{
		``,
		`null`,
		`{}`,
		`[null]`,
		`[{"name":"MissingType"}]`,
		`[{"type":""}]`,
		`[{"type":"   "}]`,
		`[{"type":" usdt.trc20 "}]`,
		`[{"type":null}]`,
		`[{"type":"usdt.trc20","min_money":null}]`,
		`[{"type":"usdt.trc20"},{"type":"usdt.trc20"}]`,
		`[{"type":"usdt.trc20","min_topup":"-1"}]`,
		`[{"type":"usdt.trc20","min_topup":"5.5"}]`,
		`[{"type":"usdt.trc20","min_topup":"abc"}]`,
		`[{"type":"usdt.trc20","min_topup":"1000000001"}]`,
		`[{"type":"usdt.trc20","min_topup":"9223372036854775807"}]`,
		`[{"type":"usdt.trc20","min_money":"-10"}]`,
		`[{"type":"usdt.trc20","min_money":"36.500"}]`,
		`[{"type":"usdt.trc20","min_money":"36.505"}]`,
		`[{"type":"usdt.trc20","min_money":".5"}]`,
		`[{"type":"usdt.trc20","min_money":"5."}]`,
		`[{"type":"usdt.trc20","min_money":"1e2"}]`,
		`[{"type":"usdt.trc20","min_crypto_amount":"-5"}]`,
		`[{"type":"usdt.trc20","min_crypto_amount":"5.0000000"}]`,
		`[{"type":"usdt.trc20","min_crypto_amount":".5"}]`,
		`[{"type":"usdt.trc20","min_crypto_amount":"5."}]`,
		`[{"type":"usdt.trc20","min_crypto_amount":"NaN"}]`,
		`[{"type":"usdt.trc20","min_money":36.5}]`,
	}
	for _, raw := range invalidCases {
		_, err := ValidatePayMethodsJSON(raw)
		require.Error(t, err, raw)
	}
}

func TestUpdatePayMethodsByJsonStringPreservesExistingOnError(t *testing.T) {
	old := PayMethods
	t.Cleanup(func() { PayMethods = old })

	PayMethods = []map[string]string{{"type": "usdt.trc20", "name": "USDT / TRC20"}}
	err := UpdatePayMethodsByJsonString("{invalid")
	require.Error(t, err)
	require.Len(t, PayMethods, 1)
	require.Equal(t, "usdt.trc20", PayMethods[0]["type"])
}

func TestPayMethodThresholdParsers(t *testing.T) {
	method := map[string]string{
		"type":      "usdt.trc20",
		"min_topup": "12",
		"min_money": "36.5",
	}
	require.EqualValues(t, 12, PayMethodMinTopUp(method))
	require.Equal(t, "36.50", PayMethodMinMoney(method).StringFixed(2))

	require.EqualValues(t, 0, PayMethodMinTopUp(map[string]string{"min_topup": "0"}))
	require.EqualValues(t, 0, PayMethodMinTopUp(map[string]string{"min_topup": "bad"}))
	require.True(t, PayMethodMinMoney(map[string]string{"min_money": "0"}).IsZero())
	require.True(t, PayMethodMinMoney(map[string]string{"min_money": "bad"}).IsZero())
}
