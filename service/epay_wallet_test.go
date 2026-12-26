package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/require"
)

type walletTransport func(*http.Request) (*http.Response, error)

func (fn walletTransport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }

func TestWalletGrantScope(t *testing.T) {
	ctx := context.Background()
	t.Setenv(walletFile, "")
	none, err := ManageEpayWallet(ctx, 7, EpayWalletAction{Action: "status"})
	require.NoError(t, err)
	require.False(t, none.Configured)
	_, err = ManageEpayWallet(ctx, 7, EpayWalletAction{Action: "test"})
	require.Error(t, err)
	require.NoError(t, CheckWalletOption(ctx, 7, "PayMethods", `[{"type":"usdt.trc20"}]`))
	path := filepath.Join(t.TempDir(), "grant")
	t.Setenv(walletFile, path)
	require.Error(t, CheckWalletOption(ctx, 7, "PayMethods", `[{"type":"usdt.trc20"}]`))
	require.NoError(t, CheckWalletOption(ctx, 7, "PayMethods", `[]`))
	grant := `{"origin":"https://shop.invalid","pid":"123","secret":"` + strings.Repeat("ab", 32) + `"}`
	for _, bad := range []string{"http://shop.invalid", "https://shop.invalid/", "https://shop.invalid:443", "https://shop.invalid@other.invalid", "https://shop.invalid?q=x", "https://localhost"} {
		require.NoError(t, os.WriteFile(path, []byte(strings.Replace(grant, "https://shop.invalid", bad, 1)), 0600))
		_, err = readWalletGrant()
		require.ErrorIs(t, err, walletUnavailable)
	}
	require.NoError(t, os.WriteFile(path, []byte(grant), 0600))
	require.NoError(t, os.Chmod(path, 0644))
	_, err = readWalletGrant()
	require.ErrorIs(t, err, walletUnavailable)
	require.NoError(t, os.Chmod(path, 0600))
	g, err := readWalletGrant()
	require.NoError(t, err)
	require.Len(t, g.key, 32)
	require.Error(t, CheckWalletOption(ctx, 7, "PayAddress", "https://other.invalid"))
	require.Error(t, CheckWalletOption(ctx, 7, "EpayId", "124"))
	require.Error(t, CheckWalletOption(ctx, 7, "paymethods", "[]"))
	require.NoError(t, CheckWalletOption(ctx, 7, "PayAddress", "https://shop.invalid/"))
	oldOrigin, oldPID, oldKey := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
	defer func() {
		operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = oldOrigin, oldPID, oldKey
	}()
	operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey = g.Origin, "124", "pay-key-fixture"
	_, err = ManageEpayWallet(ctx, 7, EpayWalletAction{Action: "status"})
	require.ErrorIs(t, err, walletUnavailable)
	operation_setting.EpayId = g.PID
	require.True(t, g.matchesSettings())
	for _, endpoint := range []string{"127.0.0.1:443", "[::1]:443", "10.0.0.2:443", "169.254.169.254:443", "127.0.0.1:80"} {
		_, err := dialWallet(ctx, "tcp", endpoint)
		require.ErrorIs(t, err, walletUnavailable)
	}
}

func TestWalletSignedRoundTrip(t *testing.T) {
	g := walletGrant{PID: "123", Origin: "https://shop.invalid", key: []byte(strings.Repeat("z", 32))}
	mac := func(data string) string {
		h := hmac.New(sha256.New, g.key)
		h.Write([]byte(data))
		return hex.EncodeToString(h.Sum(nil))
	}
	const checkout = "/pay/submit/2026122600000012345/"
	seen := map[string]bool{}
	for _, scenario := range []string{"ok", "redirect", "badMAC", "wrongNonce", "external", "encoded", "wrongID", "large", "privateError", "malformed", "noNetworks"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			tr := walletTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				require.Equal(t, "POST", r.Method)
				require.Equal(t, g.Origin+"/epay-wallet.php", r.URL.String())
				require.Equal(t, "application/json", r.Header.Get("Content-Type"))
				encoded, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				require.Equal(t, mac("epay-wallet-v1\n"+string(encoded)), r.Header.Get(walletSignature))
				var m walletMessage
				require.NoError(t, common.Unmarshal(encoded, &m))
				require.Equal(t, 7, m.Actor)
				require.Equal(t, g.PID, m.PID)
				require.Equal(t, g.Origin, m.Origin)
				require.NotContains(t, string(encoded), "secret")
				require.Len(t, m.Nonce, 32)
				require.False(t, seen[m.Nonce])
				seen[m.Nonce] = true
				raw := `{"ok":true,"data":{"id":8,"secret":"private","checkout":"` + checkout + `"}}`
				resp := &http.Response{StatusCode: 200, Header: http.Header{}}
				switch scenario {
				case "redirect":
					resp.StatusCode = 307
					resp.Header.Set("Location", "https://other.invalid/")
				case "wrongNonce":
					m.Nonce = "other"
				case "external":
					raw = strings.Replace(raw, checkout, "//evil.invalid/", 1)
				case "encoded":
					raw = strings.Replace(raw, checkout, checkout+"%0d", 1)
				case "wrongID":
					raw = strings.Replace(raw, ":8", ":9", 1)
				case "large":
					raw += strings.Repeat(" ", 131073)
				case "privateError":
					raw = `{"ok":false,"error":"private"}`
				case "malformed":
					raw = "invalid"
				}
				resp.Header.Set(walletSignature, mac("epay-wallet-result-v1\n"+m.Nonce+"\n"+raw))
				if scenario == "badMAC" {
					raw += " "
				}
				resp.Body = io.NopCloser(strings.NewReader(raw))
				return resp, nil
			})
			a := EpayWalletAction{Action: "test", ID: 8, Revision: 2, Network: "usdt.trc20", Amount: "1.00"}
			if scenario == "noNetworks" {
				a.Action = "status"
			}
			data, err := g.send(context.Background(), 7, a, tr)
			require.Equal(t, 1, calls)
			if scenario == "ok" {
				require.NoError(t, err)
				require.Equal(t, g.Origin+checkout, data.Checkout)
				out, _ := common.Marshal(data)
				require.NotContains(t, string(out), "private")
			} else {
				require.ErrorIs(t, err, walletUnavailable)
				require.Empty(t, data.Checkout)
			}
		})
	}
}

func TestWalletPayMethods(t *testing.T) {
	old := operation_setting.PayMethods
	defer func() { operation_setting.PayMethods = old }()
	operation_setting.PayMethods = []map[string]string{{"type": "usdt.erc20"}}
	calls := 0
	status := func(_ context.Context, id int, a EpayWalletAction) (WalletResult, error) {
		calls++
		require.Equal(t, 7, id)
		require.Equal(t, "status", a.Action)
		return WalletResult{Configured: true, Networks: []walletNetwork{{Type: "usdt.trc20", Ready: true}, {Type: "usdt.polygon"}}}, nil
	}
	test := func(value string) error { return checkWalletMethods(context.Background(), 7, value, status) }
	require.NoError(t, test(`[{"type":"alipay"},{"type":"usdt.erc20","min_crypto_amount":"5.1"}]`))
	require.NoError(t, test(`[]`))
	require.Error(t, test(`[{"type":"usdt.erc20","min_money":"-1"}]`))
	require.Zero(t, calls)
	require.NoError(t, test(`[{"type":"usdt.trc20"}]`))
	require.Equal(t, 1, calls)
	require.Error(t, test(`[{"type":"usdt.trc20"},{"type":"usdt.polygon"}]`))
	require.Error(t, test(`[{"type":"USDT.TRC20"}]`))
	require.Error(t, test(`[{"type":"usdc.unknown"}]`))
}
