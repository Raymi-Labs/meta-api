package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

const walletFile = "EPAY_WALLET_BRIDGE_FILE"
const walletSignature = "X-Epay-Wallet"

var (
	walletOrigin      = regexp.MustCompile(`^https://([a-z0-9-]+\.)+[a-z0-9-]+$`)
	walletPID         = regexp.MustCompile(`^[1-9][0-9]{0,9}$`)
	checkoutPath      = regexp.MustCompile(`^/pay/submit/[0-9]{19}/$`)
	walletUnavailable = errors.New("钱包管理暂不可用，请核对授权及易支付设置后刷新")
)

type walletGrant struct {
	PID    string `json:"pid"`
	Origin string `json:"origin"`
	Secret string `json:"secret"`
	key    []byte
}

// EpayWalletAction is the entire browser-controlled surface. There is no
// editable merchant, callback, destination server or arbitrary API path.
type EpayWalletAction struct {
	Action    string `json:"action"`
	Network   string `json:"network,omitempty"`
	ID        int    `json:"id,omitempty"`
	Revision  int    `json:"revision,omitempty"`
	DefaultID int    `json:"default_id,omitempty"`
	Address   string `json:"address,omitempty"`
	Name      string `json:"name,omitempty"`
	Amount    string `json:"amount,omitempty"`
}

type walletMessage struct {
	EpayWalletAction
	PID    string `json:"pid"`
	Origin string `json:"origin"`
	Actor  int    `json:"actor"`
	Nonce  string `json:"nonce"`
	Issued int64  `json:"issued"`
}

type walletNetwork struct {
	Type      string `json:"type"`
	Available bool   `json:"available"`
	Ready     bool   `json:"ready"`
	DefaultID int    `json:"default_id"`
}
type hostedWallet struct {
	ID       int    `json:"id"`
	Revision int    `json:"revision"`
	Network  string `json:"network"`
	Name     string `json:"name"`
	Address  string `json:"address"`
	Enabled  bool   `json:"enabled"`
	Tested   bool   `json:"tested"`
	Test     string `json:"test"`
	LastPaid string `json:"last_paid"`
}

// Only explicitly mapped fields are returned to the root console.
type WalletResult struct {
	Configured bool            `json:"configured"`
	Networks   []walletNetwork `json:"networks"`
	Wallets    []hostedWallet  `json:"wallets"`
	Saved      int             `json:"saved"`
	Limit      int             `json:"limit"`
	ID         int             `json:"id,omitempty"`
	Checkout   string          `json:"checkout,omitempty"`
}

func readWalletGrant() (*walletGrant, error) {
	path := os.Getenv(walletFile)
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) {
		return nil, walletUnavailable
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, walletUnavailable
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0037 != 0 || fi.Size() > 4096 {
		return nil, walletUnavailable
	}
	var g walletGrant
	if common.DecodeJsonStrictDisallowUnknownFields(io.LimitReader(f, 4097), &g) != nil ||
		!walletOrigin.MatchString(g.Origin) || !walletPID.MatchString(g.PID) || len(g.Secret) != 64 || strings.ToLower(g.Secret) != g.Secret {
		return nil, walletUnavailable
	}
	g.key, err = hex.DecodeString(g.Secret)
	if err != nil {
		return nil, walletUnavailable
	}
	g.Secret = ""
	return &g, nil
}

func (g *walletGrant) matchesSettings() bool {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	return strings.TrimRight(operation_setting.PayAddress, "/") == g.Origin &&
		operation_setting.EpayId == g.PID && operation_setting.EpayKey != ""
}

func (g *walletGrant) sign(prefix string, body []byte) string {
	mac := hmac.New(sha256.New, g.key)
	mac.Write([]byte(prefix))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// Resolve once and dial the checked IP. TLS still validates the configured host.
// Do not use ambient proxies, redirect to a new host, or retry a write.
func dialWallet(ctx context.Context, network, endpoint string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(endpoint)
	if err != nil || port != "443" {
		return nil, walletUnavailable
	}
	addresses, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return nil, walletUnavailable
	}
	policy := common.SSRFProtection{}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	for _, a := range addresses {
		if !a.IP.IsGlobalUnicast() || !policy.IsIPAccessAllowed(a.IP) {
			continue
		}
		if conn, err := dialer.DialContext(ctx, "tcp", net.JoinHostPort(a.IP.String(), port)); err == nil {
			return conn, nil
		}
	}
	return nil, walletUnavailable
}

func ManageEpayWallet(ctx context.Context, actor int, action EpayWalletAction) (WalletResult, error) {
	g, err := readWalletGrant()
	if err != nil || actor <= 0 {
		return WalletResult{}, walletUnavailable
	}
	if g == nil && action.Action == "status" {
		return WalletResult{}, nil
	}
	if g == nil || !g.matchesSettings() {
		return WalletResult{}, walletUnavailable
	}
	return g.send(ctx, actor, action, &http.Transport{DialContext: dialWallet, DisableKeepAlives: true, MaxResponseHeaderBytes: 16384})
}

func (g *walletGrant) send(ctx context.Context, actor int, a EpayWalletAction, transport http.RoundTripper) (WalletResult, error) {
	var empty WalletResult
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return empty, walletUnavailable
	}
	msg := walletMessage{a, g.PID, g.Origin, actor, hex.EncodeToString(nonce[:]), time.Now().Unix()}
	body, err := common.Marshal(msg)
	if err != nil || len(body) > 4096 {
		return empty, walletUnavailable
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, g.Origin+"/epay-wallet.php", bytes.NewReader(body))
	if err != nil {
		return empty, walletUnavailable
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(walletSignature, g.sign("epay-wallet-v1\n", body))
	client := http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		return empty, walletUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return empty, walletUnavailable
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 131073))
	if err != nil || len(raw) > 131072 || !hmac.Equal([]byte(g.sign("epay-wallet-result-v1\n"+msg.Nonce+"\n", raw)), []byte(resp.Header.Get(walletSignature))) {
		return empty, walletUnavailable
	}
	var reply struct {
		OK    bool         `json:"ok"`
		Data  WalletResult `json:"data"`
		Error string       `json:"error"`
	}
	if common.Unmarshal(raw, &reply) != nil {
		return empty, walletUnavailable
	}
	if !reply.OK {
		switch reply.Error {
		case "stale":
			return empty, errors.New("钱包或默认路由已更新，请刷新后核对")
		case "busy", "locked":
			return empty, errors.New("该钱包已使用或仍有待付款订单，请新增钱包")
		case "unverified":
			return empty, errors.New("请先完成当前钱包的到账测试")
		case "invalid":
			return empty, errors.New("请核对网络、地址、名额和测试金额")
		default:
			return empty, walletUnavailable
		}
	}
	data := reply.Data
	data.Configured = true
	if a.Action == "status" {
		if len(data.Networks) == 0 || data.Wallets == nil {
			return empty, walletUnavailable
		}
		data.Checkout = ""
	} else {
		if data.ID < 1 || (a.ID != 0 && data.ID != a.ID) {
			return empty, walletUnavailable
		}
		if a.Action == "test" {
			if !checkoutPath.MatchString(data.Checkout) {
				return empty, walletUnavailable
			}
			data.Checkout = g.Origin + data.Checkout
		} else {
			data.Checkout = ""
		}
	}
	return data, nil
}

type walletStatusFunc func(context.Context, int, EpayWalletAction) (WalletResult, error)

// The raw PayMethods editor and the switches share this check. Existing
// entries can be removed or have their thresholds changed during an outage.
func CheckWalletOption(ctx context.Context, actor int, key, value string) error {
	if os.Getenv(walletFile) == "" {
		return nil
	}
	for _, k := range []string{"PayMethods", "PayAddress", "EpayId"} {
		if strings.EqualFold(strings.TrimSpace(key), k) && key != k {
			return walletUnavailable
		}
	}
	switch key {
	case "PayAddress", "EpayId":
		g, err := readWalletGrant()
		if err != nil || g == nil || (key == "PayAddress" && strings.TrimRight(value, "/") != g.Origin) || (key == "EpayId" && value != g.PID) {
			return walletUnavailable
		}
	case "PayMethods":
		return checkWalletMethods(ctx, actor, value, ManageEpayWallet)
	}
	return nil
}

func checkWalletMethods(ctx context.Context, actor int, value string, status walletStatusFunc) error {
	methods, err := operation_setting.ValidatePayMethodsJSON(value)
	if err != nil {
		return err
	}
	need := map[string]bool{}
	common.OptionMapRWMutex.RLock()
	active := map[string]bool{}
	for _, m := range operation_setting.PayMethods {
		active[m["type"]] = true
	}
	common.OptionMapRWMutex.RUnlock()
	for _, m := range methods {
		t := m["type"]
		lower := strings.ToLower(t)
		if !active[t] && (strings.HasPrefix(lower, "usdt.") || strings.HasPrefix(lower, "usdc.")) {
			need[t] = true
		}
	}
	if len(need) == 0 {
		return nil
	}
	data, err := status(ctx, actor, EpayWalletAction{Action: "status"})
	if err != nil {
		return walletUnavailable
	}
	for _, n := range data.Networks {
		if n.Ready {
			delete(need, n.Type)
		}
	}
	if !data.Configured || len(need) != 0 {
		return errors.New("新增网络须先通过易支付到账测试并启用默认钱包")
	}
	return nil
}
