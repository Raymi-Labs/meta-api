package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

var epayCryptoTestMethods = []string{"usdt.trc20", "usdt.erc20", "usdt.bep20", "usdt.polygon", "usdt.arbitrum", "usdt.solana", "usdc.erc20", "usdc.bep20", "usdc.polygon", "usdc.arbitrum", "usdc.base", "usdc.solana"}

func setupEpayUsdtTest(t *testing.T) *model.User {
	t.Helper()
	gin.SetMode(gin.TestMode)
	setupTopupCallbackTestDB(t)
	oldMethods := operation_setting.PayMethods
	oldPrice, oldMin := operation_setting.Price, operation_setting.MinTopUp
	oldDisplay := operation_setting.GetGeneralSetting().QuotaDisplayType
	t.Cleanup(func() {
		operation_setting.PayMethods = oldMethods
		operation_setting.Price, operation_setting.MinTopUp = oldPrice, oldMin
		operation_setting.GetGeneralSetting().QuotaDisplayType = oldDisplay
	})
	operation_setting.PayMethods = []map[string]string{{"type": "usdt.trc20", "name": "USDT / TRC20"}}
	operation_setting.Price, operation_setting.MinTopUp = 7.3, 1
	operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
	return createTopupCallbackTestUser(t, "usdt-user")
}

func requestEpayUsdt(t *testing.T, userID int, body string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Set("id", userID)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/user/pay", strings.NewReader(body))
	ctx.Request.Header.Set("Content-Type", "application/json")
	RequestEpay(ctx)
	return recorder
}

func TestEpayCryptoUsesCNYOrderAndExactPaymentType(t *testing.T) {
	for _, method := range epayCryptoTestMethods {
		t.Run(method, func(t *testing.T) {
			user := setupEpayUsdtTest(t)
			operation_setting.PayMethods = []map[string]string{{"type": method, "name": method}}
			recorder := requestEpayUsdt(t, user.Id, `{"amount":2,"payment_method":"`+method+`"}`)
			var response struct {
				Message string            `json:"message"`
				URL     string            `json:"url"`
				Data    map[string]string `json:"data"`
			}
			require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
			require.Equal(t, "success", response.Message)
			require.Equal(t, "https://epay.example.com/submit.php", response.URL)
			require.Equal(t, method, response.Data["type"])
			require.Equal(t, "14.60", response.Data["money"])
			require.Equal(t, operation_setting.EpayId, response.Data["pid"])
			topup := model.GetTopUpByTradeNo(response.Data["out_trade_no"])
			require.NotNil(t, topup)
			require.Equal(t, "CNY", topup.PaidCurrency)
			require.Equal(t, 14.6, topup.PaidMoney)
			require.Equal(t, model.PaymentProviderEpay, topup.PaymentProvider)
			require.Equal(t, method, topup.PaymentMethod)
			require.Equal(t, common.TopUpStatusPending, topup.Status)

			// Disabling the method stops new orders but must not invalidate an in-flight payment.
			operation_setting.PayMethods = nil
			disabled := requestEpayUsdt(t, user.Id, `{"amount":2,"payment_method":"`+method+`"}`)
			require.Contains(t, disabled.Body.String(), "payment method does not exist")
			params := map[string]string{
				"pid": operation_setting.EpayId, "trade_no": "EPAY-USDT-1", "out_trade_no": topup.TradeNo,
				"type": method, "name": "USDT test", "money": "14.60", "trade_status": epay.StatusTradeSuccess,
			}
			notify := func(callbackURL string) string {
				rec := httptest.NewRecorder()
				ctx, _ := gin.CreateTestContext(rec)
				ctx.Request = httptest.NewRequest(http.MethodGet, callbackURL, nil)
				EpayNotify(ctx)
				return rec.Body.String()
			}
			// The coin amount is not the CNY order amount, even with an authentic signature.
			params["money"] = "2.00"
			require.Equal(t, "fail", notify(buildSignedEpayCallbackURL(t, "/api/user/epay/notify", params)))
			params["money"] = "14.60"
			validURL := buildSignedEpayCallbackURL(t, "/api/user/epay/notify", params)
			require.Equal(t, "fail", notify(strings.Replace(validURL, "sign=", "sign=invalid", 1)))
			savedUser, err := model.GetUserById(user.Id, false)
			require.NoError(t, err)
			require.Zero(t, savedUser.Quota)
			require.Equal(t, "success", notify(validURL))
			require.Equal(t, "success", notify(validURL))
			savedUser, err = model.GetUserById(user.Id, false)
			require.NoError(t, err)
			require.Equal(t, int(2*common.QuotaPerUnit), savedUser.Quota)
			require.Equal(t, common.TopUpStatusSuccess, model.GetTopUpByTradeNo(topup.TradeNo).Status)
		})
	}
}

func TestEpayUsdtRejectsUnconfiguredType(t *testing.T) {
	user := setupEpayUsdtTest(t)
	for _, method := range []string{"usdt", "usdt.erc20", "alipay"} {
		recorder := requestEpayUsdt(t, user.Id, `{"amount":2,"payment_method":"`+method+`"}`)
		require.Contains(t, recorder.Body.String(), "payment method does not exist")
	}
	var count int64
	require.NoError(t, model.DB.Model(&model.TopUp{}).Count(&count).Error)
	require.Zero(t, count)
}

func TestSubscriptionEpayCryptoUsesCNYAndCompletesOnce(t *testing.T) {
	for _, method := range epayCryptoTestMethods {
		t.Run(method, func(t *testing.T) {
			user := setupEpayUsdtTest(t)
			operation_setting.PayMethods = []map[string]string{{"type": method, "name": method}}
			require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionIssuance{}))
			plan := &model.SubscriptionPlan{Id: 9876, Title: "USDT & USDC plan", PriceAmount: 7.3, Currency: "CNY", Enabled: true, DurationUnit: "month", DurationValue: 1}
			require.NoError(t, model.DB.Create(plan).Error)
			model.InvalidateSubscriptionPlanCache(plan.Id)
			t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })
			rec := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(rec)
			ctx.Set("id", user.Id)
			ctx.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/epay/pay", strings.NewReader(`{"plan_id":9876,"payment_method":"`+method+`","purchase_quantity":2}`))
			ctx.Request.Header.Set("Content-Type", "application/json")
			SubscriptionRequestEpay(ctx)
			var response struct {
				Message string            `json:"message"`
				Data    map[string]string `json:"data"`
			}
			require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &response))
			require.Equal(t, "success", response.Message, rec.Body.String())
			require.Equal(t, "SUB:USDT ＆ USDC plan x2", response.Data["name"])
			require.Equal(t, "USDT & USDC plan", plan.Title)
			require.Equal(t, method, response.Data["type"])
			require.Equal(t, "14.60", response.Data["money"])
			tradeNo := response.Data["out_trade_no"]
			order := model.GetSubscriptionOrderByTradeNo(tradeNo)
			require.Equal(t, model.PaymentProviderEpay, order.PaymentProvider)
			require.Equal(t, 14.6, order.Money)
			operation_setting.PayMethods = nil
			params := map[string]string{"trade_no": "EPAY-SUB-USDT", "out_trade_no": tradeNo, "type": method, "money": "14.60", "name": "test", "trade_status": epay.StatusTradeSuccess}
			for i := 0; i < 2; i++ {
				rec = httptest.NewRecorder()
				ctx, _ = gin.CreateTestContext(rec)
				ctx.Request = httptest.NewRequest(http.MethodGet, buildSignedEpayCallbackURL(t, "/api/subscription/epay/notify", params), nil)
				SubscriptionEpayNotify(ctx)
				require.Equal(t, "success", rec.Body.String())
			}
			rec = httptest.NewRecorder()
			ctx, _ = gin.CreateTestContext(rec)
			ctx.Request = httptest.NewRequest(http.MethodGet, buildSignedEpayCallbackURL(t, "/api/subscription/epay/return", params), nil)
			SubscriptionEpayReturn(ctx)
			require.Equal(t, http.StatusFound, rec.Code)
			require.NotContains(t, rec.Header().Get("Location"), "pay=fail")
			require.Equal(t, common.TopUpStatusSuccess, model.GetSubscriptionOrderByTradeNo(tradeNo).Status)
			var count int64
			require.NoError(t, model.DB.Model(&model.SubscriptionIssuance{}).Where("user_id = ?", user.Id).Count(&count).Error)
			require.EqualValues(t, 1, count)
		})
	}
}

func TestEpayCryptoMethodThresholdsRejectLowTopUpAndSubscriptionWithoutCreatingOrder(t *testing.T) {
	t.Run("topup enforces min_topup and min_money", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		operation_setting.Price = 7.3
		operation_setting.MinTopUp = 1
		operation_setting.PayMethods = []map[string]string{
			{
				"type":              "usdt.trc20",
				"name":              "USDT / TRC20",
				"min_topup":         "3",
				"min_money":         "36.50",
				"min_crypto_amount": "5",
			},
		}

		// Fails method min_topup (2 < 3)
		lowUnits := requestEpayUsdt(t, user.Id, `{"amount":2,"payment_method":"usdt.trc20"}`)
		require.Contains(t, lowUnits.Body.String(), `"message":"error"`)
		require.Contains(t, lowUnits.Body.String(), "最低充值数量为 3")

		// Passes min_topup (4 >= 3) but fails min_money (4 * 7.3 = 29.20 < 36.50)
		lowMoney := requestEpayUsdt(t, user.Id, `{"amount":4,"payment_method":"usdt.trc20"}`)
		require.Contains(t, lowMoney.Body.String(), `"message":"error"`)
		require.Contains(t, lowMoney.Body.String(), "最低实付金额为 ¥36.50")

		var count int64
		require.NoError(t, model.DB.Model(&model.TopUp{}).Count(&count).Error)
		require.Zero(t, count)

		// Exactly at min_money (5 * 7.3 = 36.50) succeeds
		okRec := requestEpayUsdt(t, user.Id, `{"amount":5,"payment_method":"usdt.trc20"}`)
		require.Contains(t, okRec.Body.String(), `"message":"success"`)
		require.NoError(t, model.DB.Model(&model.TopUp{}).Count(&count).Error)
		require.EqualValues(t, 1, count)
	})

	t.Run("topup scales method min_topup in TOKENS display mode and rejects non-unit multiples", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdc.base", "name": "USDC / Base", "min_topup": "5"},
		}
		below := requestEpayUsdt(t, user.Id, `{"amount":500000,"payment_method":"usdc.base"}`)
		require.Contains(t, below.Body.String(), `"message":"error"`)
		require.Contains(t, below.Body.String(), "2500000")

		// Non-multiple 2,750,000 must be rejected in both RequestAmount and RequestEpay to avoid overcharge/short credit
		nonMultipleQuote := httptest.NewRecorder()
		quoteCtx, _ := gin.CreateTestContext(nonMultipleQuote)
		quoteCtx.Set("id", user.Id)
		quoteCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/amount", strings.NewReader(`{"amount":2750000}`))
		quoteCtx.Request.Header.Set("Content-Type", "application/json")
		RequestAmount(quoteCtx)
		require.Contains(t, nonMultipleQuote.Body.String(), `"message":"error"`)
		require.Contains(t, nonMultipleQuote.Body.String(), "500000")

		nonMultiplePay := requestEpayUsdt(t, user.Id, `{"amount":2750000,"payment_method":"usdc.base"}`)
		require.Contains(t, nonMultiplePay.Body.String(), `"message":"error"`)
		require.Contains(t, nonMultiplePay.Body.String(), "500000")

		// Waffo also rejects non-multiple 750,000 in TOKENS mode to avoid overcharge/short credit
		oldWaffoEnabled := setting.WaffoEnabled
		setting.WaffoEnabled = true
		t.Cleanup(func() { setting.WaffoEnabled = oldWaffoEnabled })
		waffoQuote := httptest.NewRecorder()
		wqCtx, _ := gin.CreateTestContext(waffoQuote)
		wqCtx.Set("id", user.Id)
		wqCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/waffo/amount", strings.NewReader(`{"amount":750000}`))
		wqCtx.Request.Header.Set("Content-Type", "application/json")
		RequestWaffoAmount(wqCtx)
		require.Contains(t, waffoQuote.Body.String(), `"message":"error"`)
		require.Contains(t, waffoQuote.Body.String(), "500000")

		waffoPay := httptest.NewRecorder()
		wpCtx, _ := gin.CreateTestContext(waffoPay)
		wpCtx.Set("id", user.Id)
		wpCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/waffo/pay", strings.NewReader(`{"amount":750000}`))
		wpCtx.Request.Header.Set("Content-Type", "application/json")
		RequestWaffoPay(wpCtx)
		require.Contains(t, waffoPay.Body.String(), `"message":"error"`)
		require.Contains(t, waffoPay.Body.String(), "500000")

		var count int64
		require.NoError(t, model.DB.Model(&model.TopUp{}).Count(&count).Error)
		require.Zero(t, count)

		exact := requestEpayUsdt(t, user.Id, `{"amount":2500000,"payment_method":"usdc.base"}`)
		require.Contains(t, exact.Body.String(), `"message":"success"`)
	})

	t.Run("subscription enforces min_money before inserting order", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdc.solana", "name": "USDC / Solana", "min_money": "36.50", "min_crypto_amount": "5"},
		}
		require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionIssuance{}))
		plan := &model.SubscriptionPlan{
			Id: 9877, Title: "Starter", PriceAmount: 20, Currency: "CNY", Enabled: true,
			DurationUnit: "month", DurationValue: 1, PurchaseQuantityMax: 6,
		}
		require.NoError(t, model.DB.Create(plan).Error)
		model.InvalidateSubscriptionPlanCache(plan.Id)
		t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })

		// 1 * 20 = 20.00 < 36.50 rejected without creating pending order
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Set("id", user.Id)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/epay/pay", strings.NewReader(`{"plan_id":9877,"payment_method":"usdc.solana","purchase_quantity":1}`))
		ctx.Request.Header.Set("Content-Type", "application/json")
		SubscriptionRequestEpay(ctx)
		require.Contains(t, rec.Body.String(), "最低实付金额为 ¥36.50")

		var count int64
		require.NoError(t, model.DB.Model(&model.SubscriptionOrder{}).Count(&count).Error)
		require.Zero(t, count)

		// 2 * 20 = 40.00 >= 36.50 succeeds
		rec = httptest.NewRecorder()
		ctx, _ = gin.CreateTestContext(rec)
		ctx.Set("id", user.Id)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/epay/pay", strings.NewReader(`{"plan_id":9877,"payment_method":"usdc.solana","purchase_quantity":2}`))
		ctx.Request.Header.Set("Content-Type", "application/json")
		SubscriptionRequestEpay(ctx)
		require.Contains(t, rec.Body.String(), `"message":"success"`)
		require.NoError(t, model.DB.Model(&model.SubscriptionOrder{}).Count(&count).Error)
		require.EqualValues(t, 1, count)
	})

	t.Run("topup info exposes usd_exchange_rate, effective_min_topup in TOKENS mode, and custom threshold fields", func(t *testing.T) {
		setupEpayUsdtTest(t)
		oldRate := operation_setting.USDExchangeRate
		t.Cleanup(func() { operation_setting.USDExchangeRate = oldRate })
		operation_setting.USDExchangeRate = 7.25
		operation_setting.MinTopUp = 2
		operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdt.erc20", "name": "USDT / Ethereum (ERC20)", "min_topup": "5", "min_money": "36.50", "min_crypto_amount": "5"},
		}
		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		GetTopUpInfo(ctx)
		var resp struct {
			Success bool `json:"success"`
			Data    struct {
				USDExchangeRate   float64             `json:"usd_exchange_rate"`
				MinTopUp          int                 `json:"min_topup"`
				EffectiveMinTopUp int64               `json:"effective_min_topup"`
				PayMethods        []map[string]string `json:"pay_methods"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &resp))
		require.True(t, resp.Success)
		require.Equal(t, 7.25, resp.Data.USDExchangeRate)
		require.Equal(t, 2, resp.Data.MinTopUp)
		require.EqualValues(t, 1000000, resp.Data.EffectiveMinTopUp)
		require.Len(t, resp.Data.PayMethods, 1)
		require.Equal(t, "2500000", resp.Data.PayMethods[0]["effective_min_topup"])
		require.Equal(t, "36.50", resp.Data.PayMethods[0]["min_money"])
		require.Equal(t, "5", resp.Data.PayMethods[0]["min_crypto_amount"])
	})

	t.Run("half-cent rounding uses identical decimal money for threshold check, order record, and Epay money", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		oldDiscount := operation_setting.GetPaymentSetting().AmountDiscount
		t.Cleanup(func() { operation_setting.GetPaymentSetting().AmountDiscount = oldDiscount })
		// 5 * 7.3 * 0.95 = 34.675 -> decimal Round(2) = 34.68 (whereas binary float formatting can produce 34.67)
		operation_setting.Price = 7.3
		operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{5: 0.95}
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdt.trc20", "name": "USDT / TRC20", "min_money": "34.68"},
		}

		// Amount quote also reports 34.68
		quoteRec := httptest.NewRecorder()
		quoteCtx, _ := gin.CreateTestContext(quoteRec)
		quoteCtx.Set("id", user.Id)
		quoteCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/amount", strings.NewReader(`{"amount":5}`))
		quoteCtx.Request.Header.Set("Content-Type", "application/json")
		RequestAmount(quoteCtx)
		require.Contains(t, quoteRec.Body.String(), "34.68")

		// Pay succeeds at 34.68 and sends exact "34.68" to Epay and stores 34.68 on TopUp
		okRec := requestEpayUsdt(t, user.Id, `{"amount":5,"payment_method":"usdt.trc20"}`)
		var response struct {
			Message string            `json:"message"`
			Data    map[string]string `json:"data"`
		}
		require.NoError(t, common.Unmarshal(okRec.Body.Bytes(), &response))
		require.Equal(t, "success", response.Message)
		require.Equal(t, "34.68", response.Data["money"])
		topup := model.GetTopUpByTradeNo(response.Data["out_trade_no"])
		require.NotNil(t, topup)
		require.Equal(t, 34.68, topup.Money)
		require.Equal(t, 34.68, topup.PaidMoney)

		// Raising min_money by 1 cent to 34.69 rejects cleanly
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdt.trc20", "name": "USDT / TRC20", "min_money": "34.69"},
		}
		rejectRec := requestEpayUsdt(t, user.Id, `{"amount":5,"payment_method":"usdt.trc20"}`)
		require.Contains(t, rejectRec.Body.String(), "最低实付金额为 ¥34.69")

		// L1: Exact 0.01 CNY boundary is accepted consistently by both RequestAmount and RequestEpay
		operation_setting.Price = 0.01
		operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{}
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdt.trc20", "name": "USDT / TRC20"},
		}
		centQuoteRec := httptest.NewRecorder()
		centQuoteCtx, _ := gin.CreateTestContext(centQuoteRec)
		centQuoteCtx.Set("id", user.Id)
		centQuoteCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/amount", strings.NewReader(`{"amount":1}`))
		centQuoteCtx.Request.Header.Set("Content-Type", "application/json")
		RequestAmount(centQuoteCtx)
		require.Contains(t, centQuoteRec.Body.String(), `"message":"success"`)
		require.Contains(t, centQuoteRec.Body.String(), `"data":"0.01"`)

		centPayRec := requestEpayUsdt(t, user.Id, `{"amount":1,"payment_method":"usdt.trc20"}`)
		require.Contains(t, centPayRec.Body.String(), `"message":"success"`)
	})

	t.Run("subscription half-cent rounding matches order and gateway money", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdc.base", "name": "USDC / Base", "min_money": "34.68"},
		}
		require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionIssuance{}))
		plan := &model.SubscriptionPlan{
			Id: 9878, Title: "HalfCent", PriceAmount: 11.558333333333334, Currency: "CNY", Enabled: true,
			DurationUnit: "month", DurationValue: 1, PurchaseQuantityMax: 6,
		}
		require.NoError(t, model.DB.Create(plan).Error)
		model.InvalidateSubscriptionPlanCache(plan.Id)
		t.Cleanup(func() { model.InvalidateSubscriptionPlanCache(plan.Id) })

		rec := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(rec)
		ctx.Set("id", user.Id)
		ctx.Request = httptest.NewRequest(http.MethodPost, "/api/subscription/epay/pay", strings.NewReader(`{"plan_id":9878,"payment_method":"usdc.base","purchase_quantity":3}`))
		ctx.Request.Header.Set("Content-Type", "application/json")
		SubscriptionRequestEpay(ctx)
		var response struct {
			Message string            `json:"message"`
			Data    map[string]string `json:"data"`
		}
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &response))
		require.Equal(t, "success", response.Message)
		require.Equal(t, "34.68", response.Data["money"])
		order := model.GetSubscriptionOrderByTradeNo(response.Data["out_trade_no"])
		require.NotNil(t, order)
		require.Equal(t, 34.68, order.Money)
	})

	t.Run("overflowing method min_topup in TOKENS mode is rejected cleanly", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeTokens
		operation_setting.PayMethods = []map[string]string{
			{"type": "usdt.trc20", "name": "USDT / TRC20", "min_topup": "9223372036854775807"},
		}
		rec := requestEpayUsdt(t, user.Id, `{"amount":5000000,"payment_method":"usdt.trc20"}`)
		require.Contains(t, rec.Body.String(), `"message":"error"`)
		require.Contains(t, rec.Body.String(), "配置异常")
	})

	t.Run("UpdateOption rejects invalid PayMethods threshold fields and handles concurrent config updates", func(t *testing.T) {
		user := setupEpayUsdtTest(t)
		require.NoError(t, model.DB.AutoMigrate(&model.Option{}))
		oldDiscount := operation_setting.GetPaymentSetting().AmountDiscount
		t.Cleanup(func() {
			operation_setting.GetPaymentSetting().AmountDiscount = oldDiscount
		})
		for _, bad := range []string{
			`[{"type":"usdt.trc20","min_money":"-5"}]`,
			`[{"type":"usdt.trc20","min_money":"36.500"}]`,
			`[{"type":"usdt.trc20","min_money":".5"}]`,
			`[{"type":"usdt.trc20","min_topup":"1000000001"}]`,
			`[{"type":" usdt.trc20 "}]`,
			`[{"type":null}]`,
			`[{"type":"usdt.trc20"},{"type":"usdt.trc20"}]`,
		} {
			require.Error(t, model.UpdateOption("PayMethods", bad), bad)
		}
		require.NoError(t, model.UpdateOption("PayMethods", `[{"type":"usdt.trc20","name":"USDT / TRC20","min_money":"36.50","min_crypto_amount":"5"}]`))

		// Exact unit_price exposed on RequestAmount with group ratio
		oldRatio := common.TopupGroupRatio2JSONString()
		t.Cleanup(func() { _ = common.UpdateTopupGroupRatioByJSONString(oldRatio) })
		require.NoError(t, common.UpdateTopupGroupRatioByJSONString(`{"default":0.95}`))
		operation_setting.Price = 7.3
		quoteRec := httptest.NewRecorder()
		quoteCtx, _ := gin.CreateTestContext(quoteRec)
		quoteCtx.Set("id", user.Id)
		quoteCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/amount", strings.NewReader(`{"amount":1}`))
		quoteCtx.Request.Header.Set("Content-Type", "application/json")
		RequestAmount(quoteCtx)
		require.Contains(t, quoteRec.Body.String(), `"unit_price":"6.935"`)
		require.Contains(t, quoteRec.Body.String(), `"data":"6.94"`)

		var wg sync.WaitGroup
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(idx int) {
				defer wg.Done()
				for j := 0; j < 20; j++ {
					_, _ = operation_setting.FindPayMethod("usdt.trc20")
					rec := httptest.NewRecorder()
					ctx, _ := gin.CreateTestContext(rec)
					ctx.Set("id", user.Id)
					GetTopUpInfo(ctx)

					qRec := httptest.NewRecorder()
					qCtx, _ := gin.CreateTestContext(qRec)
					qCtx.Set("id", user.Id)
					qCtx.Request = httptest.NewRequest(http.MethodPost, "/api/user/amount", strings.NewReader(`{"amount":5}`))
					qCtx.Request.Header.Set("Content-Type", "application/json")
					RequestAmount(qCtx)

					_ = requestEpayUsdt(t, user.Id, `{"amount":10,"payment_method":"usdt.trc20"}`)

					if idx == 0 && j%4 == 0 {
						_ = model.UpdateOption("PayMethods", `[{"type":"usdt.trc20","name":"USDT / TRC20","min_money":"38","min_crypto_amount":"5"}]`)
						_ = model.UpdateOption("PayAddress", "https://epay.example.com")
						_ = model.UpdateOption("Price", "7.3")
						_ = model.UpdateOption("MinTopUp", "1")
						_ = model.UpdateOption("payment_setting.amount_discount", `{"10":0.95}`)
						_ = common.UpdateTopupGroupRatioByJSONString(`{"default":0.95}`)
					}
				}
			}(i)
		}
		wg.Wait()
	})
}
