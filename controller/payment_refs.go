package controller

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stripe/stripe-go/v81"
	stripeclient "github.com/stripe/stripe-go/v81/client"
)

var (
	epayPaymentRefsLoader     = loadEpayPaymentRefs
	stripePaymentRefsLoader   = loadStripePaymentRefs
	errPaymentRefsUnavailable = errors.New("上游支付信息暂不可用")
	paymentReferenceTasks     sync.WaitGroup
	paymentRefSlots           = make(chan struct{}, 16)
	paymentRefInFlight        sync.Map
)

const epayRefTimeout = 5 * time.Second
const stripeRefTimeout = 8 * time.Second

func configuredEpayLookup() func(context.Context, string) (model.PaymentReferences, error) {
	common.OptionMapRWMutex.RLock()
	addr, pid, key := operation_setting.PayAddress, operation_setting.EpayId, operation_setting.EpayKey
	common.OptionMapRWMutex.RUnlock()
	load := epayPaymentRefsLoader
	return func(ctx context.Context, trade string) (model.PaymentReferences, error) {
		ctx, cancel := context.WithTimeout(ctx, epayRefTimeout)
		defer cancel()
		return load(ctx, addr, pid, key, trade)
	}
}

// The merchant key is a query parameter: never follow redirects (including
// their Referer header), return a request URL, or surface a gateway error body.
func loadEpayPaymentRefs(ctx context.Context, address, pid, key, trade string) (model.PaymentReferences, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil || pid == "" || key == "" || trade == "" {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	u = u.JoinPath("api.php")
	u.Fragment = ""
	u.RawQuery = url.Values{"act": {"order"}, "pid": {pid}, "key": {key}, "out_trade_no": {trade}}.Encode()
	client := &http.Client{Timeout: epayRefTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	resp, err := client.Do(req)
	if err != nil {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	const maxOrderBytes = 64 << 10
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxOrderBytes+1))
	if err != nil || len(body) > maxOrderBytes {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	var result struct {
		Code          json.Number     `json:"code"`
		Trade         json.RawMessage `json:"trade_no"`
		PlatformTrade json.RawMessage `json:"out_trade_no"`
		Channel       json.RawMessage `json:"api_trade_no"`
		Bill          json.RawMessage `json:"bill_trade_no"`
		Method        string          `json:"type"`
	}
	if err := common.Unmarshal(body, &result); err != nil || result.Code != "1" {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	if len(result.PlatformTrade) > 0 && common.GetJsonType(result.PlatformTrade) != "null" && epayTradeID(result.PlatformTrade) != trade {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	channel := epayTradeID(result.Channel)
	if channel == "" {
		channel = epayTradeID(result.Bill)
	}
	refs := (model.PaymentReferences{}).Merge(model.PaymentReferences{ProviderTradeNo: epayTradeID(result.Trade), ChannelTradeNo: channel, ActualPaymentMethod: result.Method})
	if refs == (model.PaymentReferences{}) {
		return refs, errPaymentRefsUnavailable
	}
	return refs, nil
}

// Some gateways encode long all-digit IDs as JSON numbers. Keep the original
// digits instead of converting the identifier to a float.
func epayTradeID(raw json.RawMessage) string {
	switch common.GetJsonType(raw) {
	case "string":
		return strings.TrimSpace(common.JsonRawMessageToString(raw))
	case "number":
		s := strings.TrimSpace(string(raw))
		if strings.Trim(s, "0123456789") == "" {
			return s
		}
	}
	return ""
}

type stripeRefQuery struct{ Customer, Reference, Session, Intent, Invoice, Charge string }

func (q stripeRefQuery) usable() bool {
	return q.Intent != "" || q.Invoice != "" || q.Charge != "" || (q.Reference != "" && (q.Customer != "" || q.Session != ""))
}

func configuredStripeLookup() func(context.Context, stripeRefQuery) (model.PaymentReferences, error) {
	common.OptionMapRWMutex.RLock()
	key := setting.StripeApiSecret
	common.OptionMapRWMutex.RUnlock()
	load := stripePaymentRefsLoader
	return func(ctx context.Context, q stripeRefQuery) (model.PaymentReferences, error) {
		ctx, cancel := context.WithTimeout(ctx, stripeRefTimeout)
		defer cancel()
		return load(ctx, key, q)
	}
}

func loadStripePaymentRefs(ctx context.Context, key string, q stripeRefQuery) (model.PaymentReferences, error) {
	if key == "" || !q.usable() {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	// The default SDK logger can print provider errors that quote the supplied key.
	api := stripeclient.New(key, stripe.NewBackendsWithConfig(&stripe.BackendConfig{
		LeveledLogger:     &stripe.LeveledLogger{Level: stripe.LevelNull},
		MaxNetworkRetries: stripe.Int64(0),
	}))
	return queryStripePaymentRefs(ctx, api, q)
}

func queryStripePaymentRefs(ctx context.Context, api *stripeclient.API, q stripeRefQuery) (model.PaymentReferences, error) {
	getIntent := func(id string) (model.PaymentReferences, error) {
		params := &stripe.PaymentIntentParams{}
		params.Context = ctx
		params.AddExpand("latest_charge")
		intent, err := api.PaymentIntents.Get(id, params)
		if err != nil || intent == nil || intent.ID != id {
			return model.PaymentReferences{}, errPaymentRefsUnavailable
		}
		return stripeReferencesFromPaymentIntent(intent), nil
	}
	if q.Intent != "" {
		return getIntent(q.Intent)
	}
	if q.Charge != "" {
		params := &stripe.ChargeParams{}
		params.Context = ctx
		charge, err := api.Charges.Get(q.Charge, params)
		if err != nil || charge == nil || charge.ID != q.Charge {
			return model.PaymentReferences{}, errPaymentRefsUnavailable
		}
		return stripeReferencesFromPaymentIntent(&stripe.PaymentIntent{LatestCharge: charge}), nil
	}
	if q.Invoice != "" {
		params := &stripe.InvoiceParams{}
		params.Context = ctx
		params.AddExpand("payment_intent.latest_charge")
		inv, err := api.Invoices.Get(q.Invoice, params)
		if err != nil || inv == nil || inv.ID != q.Invoice || inv.PaymentIntent == nil {
			return model.PaymentReferences{}, errPaymentRefsUnavailable
		}
		return stripeReferencesFromPaymentIntent(inv.PaymentIntent), nil
	}
	fromSession := func(s *stripe.CheckoutSession) (model.PaymentReferences, bool) {
		if s == nil || s.ClientReferenceID != q.Reference || s.PaymentStatus != stripe.CheckoutSessionPaymentStatusPaid || (q.Customer != "" && s.Customer != nil && s.Customer.ID != q.Customer) || s.PaymentIntent == nil {
			return model.PaymentReferences{}, false
		}
		refs := stripeReferencesFromPaymentIntent(s.PaymentIntent)
		if (s.PaymentIntent.LatestCharge == nil || s.PaymentIntent.LatestCharge.PaymentMethodDetails == nil) && s.PaymentIntent.ID != "" {
			if fresh, err := getIntent(s.PaymentIntent.ID); err == nil {
				refs = refs.Merge(fresh)
			}
		}
		return refs, refs.ProviderTradeNo != ""
	}
	if q.Session != "" {
		params := &stripe.CheckoutSessionParams{}
		params.Context = ctx
		params.AddExpand("payment_intent.latest_charge")
		s, err := api.CheckoutSessions.Get(q.Session, params)
		if err == nil && s != nil && s.ID == q.Session {
			if refs, ok := fromSession(s); ok {
				return refs, nil
			}
		}
	}
	if q.Customer == "" || q.Reference == "" {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	params := &stripe.CheckoutSessionListParams{Customer: stripe.String(q.Customer), ListParams: stripe.ListParams{Limit: stripe.Int64(100)}}
	params.Context = ctx
	params.AddExpand("data.payment_intent")
	params.AddExpand("data.payment_intent.latest_charge")
	for it := api.CheckoutSessions.List(params); it.Next(); {
		if refs, ok := fromSession(it.CheckoutSession()); ok {
			return refs, nil
		}
	}
	return model.PaymentReferences{}, errPaymentRefsUnavailable
}

// Decode optional evidence independently of the fulfillment payload. The Stripe
// resource accepts both an ID string and an expanded PaymentIntent.
func stripeEventIntent(raw json.RawMessage) (string, model.PaymentReferences) {
	var intent stripe.PaymentIntent
	if len(raw) == 0 || common.Unmarshal(raw, &intent) != nil {
		return "", model.PaymentReferences{}
	}
	return intent.ID, stripeReferencesFromPaymentIntent(&intent)
}

func stripeReferencesFromPaymentIntent(intent *stripe.PaymentIntent) model.PaymentReferences {
	var refs model.PaymentReferences
	if intent == nil {
		return refs
	}
	refs.ProviderTradeNo = intent.ID
	charge := intent.LatestCharge
	if charge == nil {
		return refs
	}
	if charge.ID != "" {
		refs.ProviderTradeNo = charge.ID
	}
	if d := charge.PaymentMethodDetails; d != nil {
		refs.ActualPaymentMethod = model.NormalizePaymentMethod(string(d.Type))
		switch refs.ActualPaymentMethod {
		case "wechat", "wechat_pay":
			refs.ActualPaymentMethod = "wechat_pay"
			if d.WeChatPay != nil {
				refs.ChannelTradeNo = d.WeChatPay.TransactionID
			}
		case "alipay":
			if d.Alipay != nil {
				refs.ChannelTradeNo = d.Alipay.TransactionID
			}
		}
	}
	return refs
}

// Stripe cards do not expose a wallet transaction_id. Treat a charge + actual
// non-wallet method as complete; never invent a terminal ID.
func needsPaymentLookup(provider string, refs model.PaymentReferences) bool {
	if refs.ProviderTradeNo == "" || refs.ActualPaymentMethod == "" {
		return true
	}
	if provider == model.PaymentProviderStripe {
		if strings.HasPrefix(refs.ProviderTradeNo, "pi_") {
			return true
		}
		switch refs.ActualPaymentMethod {
		case "wechat_pay", "alipay":
			return refs.ChannelTradeNo == ""
		default:
			return false
		}
	}
	return refs.ChannelTradeNo == ""
}

// Settlement never waits on upstream I/O. Coalesce replays and bound total
// in-flight work; a skipped/failed lookup is recoverable by replay or admin sync.
func schedulePaymentRefs(trade string, subscription bool, lookup func(context.Context) (model.PaymentReferences, error)) {
	key := struct {
		trade        string
		subscription bool
	}{trade, subscription}
	if _, ok := paymentRefInFlight.LoadOrStore(key, struct{}{}); ok {
		return
	}
	select {
	case paymentRefSlots <- struct{}{}:
	default:
		paymentRefInFlight.Delete(key)
		common.SysLog("支付单号查单繁忙，可稍后同步")
		return
	}
	paymentReferenceTasks.Add(1)
	go func() {
		defer paymentReferenceTasks.Done()
		defer func() { <-paymentRefSlots; paymentRefInFlight.Delete(key) }()
		refs, err := lookup(context.Background())
		if err != nil {
			common.SysLog("支付单号上游查单未完成，已保留入账结果")
			return
		}
		if refs == (model.PaymentReferences{}) {
			return
		}
		if subscription {
			err = model.UpdateSubscriptionPaymentRefs(trade, refs)
		} else {
			err = model.UpdateTopUpPaymentRefs(0, trade, refs)
		}
		if err != nil {
			common.SysLog("支付单号补全写入失败，可稍后同步")
		}
	}()
}

func scheduleEpayPaymentRefs(trade string, subscription bool, known model.PaymentReferences) {
	if !needsPaymentLookup(model.PaymentProviderEpay, known) {
		return
	}
	load := configuredEpayLookup()
	schedulePaymentRefs(trade, subscription, func(ctx context.Context) (model.PaymentReferences, error) { return load(ctx, trade) })
}

func scheduleStripePaymentRefs(q stripeRefQuery, subscription bool, known model.PaymentReferences) {
	if !q.usable() || !needsPaymentLookup(model.PaymentProviderStripe, known) {
		return
	}
	load := configuredStripeLookup()
	schedulePaymentRefs(q.Reference, subscription, func(ctx context.Context) (model.PaymentReferences, error) { return load(ctx, q) })
}
