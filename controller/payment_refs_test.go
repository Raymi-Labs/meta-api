package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/stripe/stripe-go/v81"
	stripeclient "github.com/stripe/stripe-go/v81/client"
)

// Only the test gateway's CA is injected. The production client still owns
// the protocol, redirect and timeout policies.
func newEpayRefsTLSServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	previous := epayPaymentRefsTransport
	epayPaymentRefsTransport = server.Client().Transport
	t.Cleanup(func() { epayPaymentRefsTransport = previous })
	return server
}

func expirePaymentRefCooldown(t *testing.T, trade string) {
	t.Helper()
	_, cooling := paymentRefAutoCooldown.MustGet(trade)
	require.True(t, cooling)
	const ttl = time.Millisecond
	paymentRefAutoCooldown.SetWithTTL(trade, struct{}{}, ttl)
	time.Sleep(2 * ttl) // Leave the expired entry in the cache for the next callback.
}

func TestLoadEpayPaymentRefs_ParsesOfficialTradeNumber(t *testing.T) {
	server := newEpayRefsTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "order", r.URL.Query().Get("act"))
		require.Equal(t, "1000", r.URL.Query().Get("pid"))
		_, _ = w.Write([]byte(`{"code":1,"status":1,"trade_no":"gateway-1","api_trade_no":"official-1","type":"wxpay"}`))
	})
	refs, err := loadEpayPaymentRefs(context.Background(), server.URL, "1000", "secret", "platform-1")
	require.NoError(t, err)
	require.Equal(t, "gateway-1", refs.ProviderTradeNo)
	require.Equal(t, "official-1", refs.ChannelTradeNo)
	require.Equal(t, "wxpay", refs.ActualPaymentMethod)
}

func TestStripeReferencesFromPaymentIntent(t *testing.T) {
	intent := &stripe.PaymentIntent{ID: "pi_123", LatestCharge: &stripe.Charge{ID: "ch_123", PaymentMethodDetails: &stripe.ChargePaymentMethodDetails{
		Type:      "wechat_pay",
		WeChatPay: &stripe.ChargePaymentMethodDetailsWeChatPay{TransactionID: "wx_123"},
	}}}
	refs := stripeReferencesFromPaymentIntent(intent)
	require.Equal(t, "ch_123", refs.ProviderTradeNo)
	require.Equal(t, "wx_123", refs.ChannelTradeNo)
	require.Equal(t, "wechat_pay", refs.ActualPaymentMethod)
}

func TestLoadStripePaymentRefs_QueriesIntentSessionAndPagedHistory(t *testing.T) {
	gin.SetMode(gin.TestMode)
	hasExpand := func(r *http.Request, value string) bool {
		for key, values := range r.URL.Query() {
			if strings.HasPrefix(key, "expand[") || key == "expand" {
				for _, candidate := range values {
					if candidate == value {
						return true
					}
				}
			}
		}
		return false
	}

	listCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/payment_intents/pi_123":
			require.True(t, hasExpand(r, "latest_charge"), r.URL.RawQuery)
			_, _ = w.Write([]byte(`{"id":"pi_123","latest_charge":{"id":"ch_123","payment_method_details":{"type":"alipay","alipay":{"transaction_id":"ali_123"}}}}`))
		case "/v1/checkout/sessions/cs_123":
			require.True(t, hasExpand(r, "payment_intent.latest_charge"), r.URL.RawQuery)
			_, _ = w.Write([]byte(`{"id":"cs_123","client_reference_id":"sub_ref_123","payment_status":"paid","payment_intent":{"id":"pi_234","latest_charge":{"id":"ch_234","payment_method_details":{"type":"wechat_pay","wechat_pay":{"transaction_id":"wx_234"}}}}}`))
		case "/v1/checkout/sessions":
			require.Equal(t, "100", r.URL.Query().Get("limit"))
			require.True(t, hasExpand(r, "data.payment_intent"))
			require.True(t, hasExpand(r, "data.payment_intent.latest_charge"))
			listCalls++
			require.Equal(t, "cus_123", r.URL.Query().Get("customer"))
			if listCalls == 1 {
				require.Empty(t, r.URL.Query().Get("starting_after"))
				_, _ = w.Write([]byte(`{"object":"list","has_more":true,"data":[{"id":"cs_old","client_reference_id":"other","payment_status":"paid","payment_intent":{"id":"pi_old","latest_charge":{"id":"ch_old","payment_method_details":{"type":"card"}}}}]}`))
				return
			}
			require.Equal(t, "cs_old", r.URL.Query().Get("starting_after"))
			_, _ = w.Write([]byte(`{"object":"list","has_more":false,"data":[{"id":"cs_match","client_reference_id":"sub_ref_match","payment_status":"paid","payment_intent":{"id":"pi_match","latest_charge":{"id":"ch_match","payment_method_details":{"type":"wechat_pay","wechat_pay":{"transaction_id":"wx_match"}}}}}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	api := stripeclient.New("rk_test_fixture", stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: stripe.String(server.URL), HTTPClient: server.Client(), MaxNetworkRetries: stripe.Int64(0), LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull}}))
	intentRefs, err := queryStripePaymentRefs(context.Background(), api, stripeRefQuery{Intent: "pi_123"})
	require.NoError(t, err)
	require.Equal(t, "ch_123", intentRefs.ProviderTradeNo)
	require.Equal(t, "ali_123", intentRefs.ChannelTradeNo)
	require.Equal(t, "alipay", intentRefs.ActualPaymentMethod)

	sessionRefs, err := queryStripePaymentRefs(context.Background(), api, stripeRefQuery{Reference: "sub_ref_123", Session: "cs_123"})
	require.NoError(t, err)
	require.Equal(t, "ch_234", sessionRefs.ProviderTradeNo)
	require.Equal(t, "wx_234", sessionRefs.ChannelTradeNo)
	require.Equal(t, "wechat_pay", sessionRefs.ActualPaymentMethod)

	pagedRefs, err := queryStripePaymentRefs(context.Background(), api, stripeRefQuery{Reference: "sub_ref_match", Customer: "cus_123"})
	require.NoError(t, err)
	require.Equal(t, 2, listCalls)
	require.Equal(t, "ch_match", pagedRefs.ProviderTradeNo)
	require.Equal(t, "wx_match", pagedRefs.ChannelTradeNo)
	require.Equal(t, "wechat_pay", pagedRefs.ActualPaymentMethod)
}

func TestStripeCheckoutSessionHistoryStopsAtMaxPages(t *testing.T) {
	for _, matchPage := range []int{5, 6} {
		t.Run(fmt.Sprintf("match on page %d", matchPage), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				page := int(calls.Add(1))
				cursor := ""
				if page > 1 {
					cursor = fmt.Sprintf("cs_%d", page-1)
				}
				if r.URL.Path != "/v1/checkout/sessions" || r.URL.Query().Get("customer") != "cus_history" || r.URL.Query().Get("limit") != "100" || r.URL.Query().Get("starting_after") != cursor {
					t.Errorf("unexpected history query on page %d", page)
				}
				ref := "other"
				if page == matchPage {
					ref = "target"
				}
				fmt.Fprintf(w, `{"has_more":%t,"data":[{"id":"cs_%d","client_reference_id":%q,"payment_status":"paid","payment_intent":{"id":"pi_match","latest_charge":{"id":"ch_match","payment_method_details":{"type":"card"}}}}]}`, page < matchPage, page, ref)
			}))
			defer server.Close()
			api := stripeclient.New("rk_test_fixture", stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: stripe.String(server.URL), HTTPClient: server.Client(), MaxNetworkRetries: stripe.Int64(0), LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull}}))
			refs, err := queryStripePaymentRefs(context.Background(), api, stripeRefQuery{Reference: "target", Customer: "cus_history"})
			require.EqualValues(t, 5, calls.Load()) // Short pages must still count as a full request.
			if matchPage == 5 {
				require.NoError(t, err)
				require.Equal(t, "ch_match", refs.ProviderTradeNo)
			} else {
				require.ErrorIs(t, err, errPaymentRefsUnavailable)
				require.Empty(t, refs)
			}
		})
	}
}

func TestLoadEpayPaymentRefsRequiresPaidOrder(t *testing.T) {
	for _, tc := range []struct {
		name, fields string
		paid         bool
	}{
		{"paid string with bill fallback", `"code":1,"status":"1"`, true},
		{"unsuccessful query", `"code":0,"status":1`, false},
		{"unpaid number", `"code":1,"status":0`, false},
		{"unpaid string", `"code":1,"status":"0"`, false},
		{"missing status", `"code":1`, false},
		{"null status", `"code":1,"status":null`, false},
		{"invalid status", `"code":1,"status":true`, false},
		{"malformed paid string", `"code":1,"status":" 1 "`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newEpayRefsTLSServer(t, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, `{%s,"out_trade_no":"ours","trade_no":"gateway","bill_trade_no":"bill","type":"alipay"}`, tc.fields)
			})
			refs, err := loadEpayPaymentRefs(context.Background(), srv.URL, "1000", "fixture-key", "ours")
			if tc.paid {
				require.NoError(t, err)
				require.Equal(t, "bill", refs.ChannelTradeNo)
			} else {
				require.ErrorIs(t, err, errPaymentRefsUnavailable)
				require.Empty(t, refs)
			}
		})
	}
}

func TestLoadEpayPaymentRefsRejectsHTTPWithoutRequest(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		fmt.Fprint(w, `{"code":1,"status":1,"trade_no":"gateway"}`)
	}))
	defer server.Close()
	refs, err := loadEpayPaymentRefs(context.Background(), server.URL, "1000", "fixture-key", "ours")
	require.ErrorIs(t, err, errPaymentRefsUnavailable)
	require.Empty(t, refs)
	require.Zero(t, calls.Load())
}

func TestLoadEpayPaymentRefsDoesNotFollowRedirect(t *testing.T) {
	var calls, redirected atomic.Int32
	server := newEpayRefsTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api.php" {
			calls.Add(1)
			http.Redirect(w, r, "/new-order-endpoint", http.StatusFound)
			return
		}
		redirected.Add(1)
		fmt.Fprint(w, `{"code":1,"status":1,"trade_no":"redirected"}`)
	})
	refs, err := loadEpayPaymentRefs(context.Background(), server.URL, "1000", "fixture-key", "ours")
	require.ErrorIs(t, err, errPaymentRefsUnavailable)
	require.Empty(t, refs)
	require.EqualValues(t, 1, calls.Load())
	require.Zero(t, redirected.Load())
}

func TestLoadEpayPaymentRefsResponseSizeLimit(t *testing.T) {
	const limit = 64 << 10
	const paid = `{"code":1,"status":1,"trade_no":"valid"}`
	for _, size := range []int{limit, limit + 1} {
		t.Run(fmt.Sprint(size), func(t *testing.T) {
			srv := newEpayRefsTLSServer(t, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, paid, strings.Repeat(" ", size-len(paid)))
			})
			refs, err := loadEpayPaymentRefs(context.Background(), srv.URL, "1000", "fixture-key", "ours")
			if size == limit {
				require.NoError(t, err)
				require.Equal(t, "valid", refs.ProviderTradeNo)
			} else {
				require.ErrorIs(t, err, errPaymentRefsUnavailable)
				require.Empty(t, refs)
			}
		})
	}
}

func TestStripeEventIntentAcceptsStringAndExpandedObject(t *testing.T) {
	id, refs := stripeEventIntent([]byte(`"pi_string"`))
	require.Equal(t, "pi_string", id)
	require.Equal(t, "pi_string", refs.ProviderTradeNo)
	id, refs = stripeEventIntent([]byte(`{"id":"pi_expanded","latest_charge":{"id":"ch_expanded","payment_method_details":{"type":"alipay","alipay":{"transaction_id":"ali_expanded"}}}}`))
	require.Equal(t, "pi_expanded", id)
	require.Equal(t, "ch_expanded", refs.ProviderTradeNo)
	require.Equal(t, "ali_expanded", refs.ChannelTradeNo)
	require.Equal(t, "alipay", refs.ActualPaymentMethod)
}

// The first lookup stays in flight while the caller receives success. Failed
// background lookup cooldowns suppress callback replays until they expire.
func TestEpayPaymentRefsDoNotBlockSettlementAndCooldownSuppressesReplays(t *testing.T) {
	for _, subscription := range []bool{false, true} {
		t.Run(fmt.Sprint("subscription=", subscription), func(t *testing.T) {
			setupTopupCallbackTestDB(t)
			user := createTopupCallbackTestUser(t, "epay-refs")
			const trade = "merchant-order"
			paymentRefAutoCooldown.Delete(trade)
			t.Cleanup(func() { paymentRefAutoCooldown.Delete(trade) })
			notify, returned := gin.HandlerFunc(EpayNotify), gin.HandlerFunc(EpayReturn)
			if subscription {
				require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionIssuance{}))
				plan := model.SubscriptionPlan{Title: "月度服务", PriceAmount: 25, Currency: "CNY", Enabled: true, DurationUnit: "month", DurationValue: 1}
				require.NoError(t, model.DB.Create(&plan).Error)
				order := model.SubscriptionOrder{UserId: user.Id, PlanId: plan.Id, Money: 25, TradeNo: trade, PaymentMethod: "wxpay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending}
				require.NoError(t, order.Insert())
				notify, returned = SubscriptionEpayNotify, SubscriptionEpayReturn
			} else {
				require.NoError(t, (&model.TopUp{UserId: user.Id, Amount: 25, Money: 25, PaidMoney: 25, PaidCurrency: "CNY", TradeNo: trade, PaymentMethod: "wxpay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending}).Insert())
			}
			url := buildSignedEpayCallbackURL(t, "/callback", map[string]string{"out_trade_no": trade, "trade_no": "gateway-25", "type": "alipay", "money": "25.00", "trade_status": "TRADE_SUCCESS"})
			call := func(handler gin.HandlerFunc) *httptest.ResponseRecorder {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				c.Request = httptest.NewRequest(http.MethodGet, url, nil)
				handler(c)
				return w
			}
			release := make(chan struct{})
			var once sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			started := make(chan struct{})
			epayPaymentRefsLoader = func(ctx context.Context, _, _, _, _ string) (model.PaymentReferences, error) {
				close(started)
				select {
				case <-release:
				case <-ctx.Done():
				}
				return model.PaymentReferences{}, errors.New("gateway URL contains test private key")
			}
			done := make(chan *httptest.ResponseRecorder, 1)
			go func() { done <- call(notify) }()
			select {
			case w := <-done:
				require.Equal(t, "success", w.Body.String())
			case <-time.After(2 * time.Second):
				t.Fatal("notification waited for lookup")
			}
			select {
			case <-started:
			case <-time.After(2 * time.Second):
				t.Fatal("missing best-effort lookup")
			}
			want := model.PaymentReferences{ProviderTradeNo: "gateway-25", ActualPaymentMethod: "alipay"}
			assertRefs := func() {
				t.Helper()
				u := model.GetTopUpByTradeNo(trade)
				require.NotNil(t, u)
				require.Equal(t, common.TopUpStatusSuccess, u.Status)
				require.Equal(t, want, u.PaymentRefs())
				if subscription {
					require.Equal(t, want, model.GetSubscriptionOrderByTradeNo(trade).PaymentRefs())
				}
			}
			assertRefs()
			unblock()
			paymentReferenceTasks.Wait()
			assertRefs()
			var calls atomic.Int32
			epayPaymentRefsLoader = func(ctx context.Context, _, _, _, id string) (model.PaymentReferences, error) {
				calls.Add(1)
				if _, ok := ctx.Deadline(); !ok || id != trade {
					return model.PaymentReferences{}, errors.New("wrong lookup scope")
				}
				return model.PaymentReferences{ChannelTradeNo: "official-25"}, nil
			}
			w := call(returned)
			require.Equal(t, http.StatusFound, w.Code)
			require.Contains(t, w.Header().Get("Location"), "pay=success")
			paymentReferenceTasks.Wait()
			require.Zero(t, calls.Load(), "callback replay must respect the automatic retry cooldown")
			assertRefs()
			require.Equal(t, "success", call(notify).Body.String())
			paymentReferenceTasks.Wait()
			require.Zero(t, calls.Load())

			expirePaymentRefCooldown(t, trade)
			w = call(returned)
			require.Equal(t, http.StatusFound, w.Code)
			paymentReferenceTasks.Wait()
			want.ChannelTradeNo = "official-25"
			assertRefs()
			require.Equal(t, "success", call(notify).Body.String())
			paymentReferenceTasks.Wait()
			require.EqualValues(t, 1, calls.Load())
			if subscription {
				var n int64
				require.NoError(t, model.DB.Model(&model.SubscriptionIssuance{}).Count(&n).Error)
				require.EqualValues(t, 1, n)
			} else {
				saved, err := model.GetUserById(user.Id, false)
				require.NoError(t, err)
				require.Equal(t, int(25*common.QuotaPerUnit), saved.Quota)
			}
		})
	}
}

func TestEpayPaymentRefsPreserveLongIDsAndRejectMismatchedOrder(t *testing.T) {
	const key = "private-fixture-key"
	for _, test := range []struct{ name, body, channel string }{
		{"numeric", `{"code":"1","status":1,"out_trade_no":"ours","api_trade_no":2026110823001422481401879745}`, "2026110823001422481401879745"},
		{"different order", `{"code":1,"status":1,"out_trade_no":"another","api_trade_no":"wrong"}`, ""},
		{"upstream message", `{"code":0,"msg":"private-fixture-key"}`, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			srv := newEpayRefsTLSServer(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/payments/api.php" || r.URL.Query().Get("key") != key || r.URL.Query().Get("out_trade_no") != "ours" {
					t.Error("incorrect order query")
				}
				fmt.Fprint(w, test.body)
			})
			refs, err := loadEpayPaymentRefs(context.Background(), srv.URL+"/payments/", "merchant", key, "ours")
			if test.channel == "" {
				require.Error(t, err)
				require.NotContains(t, err.Error(), key)
				require.Empty(t, refs)
				return
			}
			require.NoError(t, err)
			require.Equal(t, test.channel, refs.ChannelTradeNo)
		})
	}
}

func TestStripePaymentRefsUnavailableKeepsPIAndReplayUpgradesCharge(t *testing.T) {
	setupTopupCallbackTestDB(t)
	u := createTopupCallbackTestUser(t, "stripe-fallback")
	top := &model.TopUp{TradeNo: "ref_fallback", Amount: 25, Money: 25, PaidMoney: 25, PaidCurrency: "CNY", UserId: u.Id, PaymentMethod: "stripe", Status: common.TopUpStatusPending}
	require.NoError(t, top.Insert())
	paymentRefAutoCooldown.Delete(top.TradeNo)
	t.Cleanup(func() { paymentRefAutoCooldown.Delete(top.TradeNo) })
	event := stripe.Event{Type: stripe.EventTypeCheckoutSessionCompleted, Data: &stripe.EventData{Raw: []byte(`{"id":"cs_fallback","client_reference_id":"ref_fallback","payment_intent":{"id":"pi_fallback"},"status":"complete","payment_status":"paid","currency":"cny","amount_total":2500}`)}}
	var calls atomic.Int32
	stripePaymentRefsLoader = func(ctx context.Context, _ string, q stripeRefQuery) (model.PaymentReferences, error) {
		if _, ok := ctx.Deadline(); !ok || q.Intent != "pi_fallback" || q.Session != "cs_fallback" {
			return model.PaymentReferences{}, errors.New("wrong request")
		}
		if calls.Add(1) == 1 {
			return model.PaymentReferences{}, errors.New("fixture-secret-from-upstream")
		}
		return model.PaymentReferences{ProviderTradeNo: "ch_fallback", ActualPaymentMethod: "card"}, nil
	}
	require.NoError(t, sessionCompleted(event, "127.0.0.1"))
	paymentReferenceTasks.Wait()
	saved := model.GetTopUpById(top.Id)
	require.Equal(t, common.TopUpStatusSuccess, saved.Status)
	require.Equal(t, "pi_fallback", saved.ProviderTradeNo)
	require.Empty(t, saved.ActualPaymentMethod)
	for i := 0; i < 2; i++ {
		require.NoError(t, sessionCompleted(event, "127.0.0.1"))
		paymentReferenceTasks.Wait()
	}
	require.EqualValues(t, 1, calls.Load(), "callback replays must not repeat a failed lookup during cooldown")
	require.Equal(t, model.PaymentReferences{ProviderTradeNo: "pi_fallback"}, model.GetTopUpById(top.Id).PaymentRefs())
	expirePaymentRefCooldown(t, top.TradeNo)
	require.NoError(t, sessionCompleted(event, "127.0.0.1"))
	paymentReferenceTasks.Wait()
	require.EqualValues(t, 2, calls.Load())
	require.Equal(t, model.PaymentReferences{ProviderTradeNo: "ch_fallback", ActualPaymentMethod: "card"}, model.GetTopUpById(top.Id).PaymentRefs())
	user, err := model.GetUserById(u.Id, false)
	require.NoError(t, err)
	require.Equal(t, int(25*common.QuotaPerUnit), user.Quota)
}
