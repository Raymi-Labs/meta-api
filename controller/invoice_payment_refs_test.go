package controller

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func disableInvoicePaymentFee(t *testing.T) {
	t.Helper()
	original := common.InvoiceServiceFeeRate
	common.InvoiceServiceFeeRate = 0
	t.Cleanup(func() { common.InvoiceServiceFeeRate = original })
}

func invoicePaymentRefsContext(role int, id int) (*gin.Context, *httptest.ResponseRecorder) {
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/api/user/invoices/"+fmt.Sprint(id)+"/sync-payment-refs", nil)
	ctx.Params = gin.Params{{Key: "id", Value: fmt.Sprint(id)}}
	ctx.Set("role", role)
	return ctx, recorder
}

func TestSyncInvoicePaymentRefs_RequiresAdmin(t *testing.T) {
	setupTopupCallbackTestDB(t)
	ctx, recorder := invoicePaymentRefsContext(common.RoleCommonUser, 1)
	SyncInvoicePaymentRefs(ctx)
	require.Equal(t, http.StatusForbidden, recorder.Code)
}

func TestSyncInvoicePaymentRefs_IdempotentAndRedactsWarnings(t *testing.T) {
	disableInvoicePaymentFee(t)
	setupTopupCallbackTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	user := createTopupCallbackTestUser(t, "invoice-ref-admin")
	topup := &model.TopUp{UserId: user.Id, Amount: 100, Money: 88, PaidMoney: 88, PaidCurrency: "CNY", TradeNo: "REF-ADMIN-001", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusSuccess}
	require.NoError(t, topup.Insert())
	request, err := model.CreateInvoiceRequest(user.Id, model.CreateInvoiceRequestInput{
		InvoiceContent: operation_setting.DefaultInvoiceContentOptions()[0],
		TitleType:      model.InvoiceTitleTypeCompany,
		Title:          "测试公司",
		TaxNumber:      "TAX-REF",
		Email:          "invoice-ref@example.com",
		NeedDetailBill: true,
		Orders:         []model.InvoiceOrderRef{{OrderType: model.PaymentRecordTypeTopUp, Id: topup.Id}},
	})
	require.NoError(t, err)

	oldLoader := epayPaymentRefsLoader
	t.Cleanup(func() { epayPaymentRefsLoader = oldLoader })
	t.Cleanup(func() { paymentRefAutoCooldown.Delete(topup.TradeNo) })
	epayPaymentRefsLoader = func(context.Context, string, string, string, string) (model.PaymentReferences, error) {
		return model.PaymentReferences{ProviderTradeNo: "gateway-admin"}, nil
	}
	scheduleEpayPaymentRefs(topup.TradeNo, false, topup.PaymentRefs())
	paymentReferenceTasks.Wait()
	partial := model.GetTopUpById(topup.Id).PaymentRefs()
	require.Equal(t, model.PaymentReferences{ProviderTradeNo: "gateway-admin"}, partial)
	epays := 0
	epayPaymentRefsLoader = func(_ context.Context, _, _, _, tradeNo string) (model.PaymentReferences, error) {
		epays++
		if tradeNo != topup.TradeNo {
			return model.PaymentReferences{}, errors.New("secret=callback-secret")
		}
		return model.PaymentReferences{ChannelTradeNo: "official-admin", ProviderTradeNo: "gateway-admin", ActualPaymentMethod: "alipay"}, nil
	}
	scheduleEpayPaymentRefs(topup.TradeNo, false, partial)
	paymentReferenceTasks.Wait()
	require.Zero(t, epays, "a partial response starts the callback cooldown")

	ctx, recorder := invoicePaymentRefsContext(common.RoleAdminUser, request.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), `"synced":1`)
	require.Contains(t, recorder.Body.String(), "official-admin")
	require.Equal(t, 1, epays)
	require.NotContains(t, recorder.Body.String(), "callback-secret")

	ctx, recorder = invoicePaymentRefsContext(common.RoleAdminUser, request.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Equal(t, 1, epays, "complete references should not trigger another upstream query")
	require.Contains(t, recorder.Body.String(), `"synced":0`)
}

func TestSyncInvoicePaymentRefsOverallTimeoutKeepsEarlierWrites(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		setupTopupCallbackTestDB(t)
		require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
		user := createTopupCallbackTestUser(t, "invoice-ref-timeout")
		invoice := model.InvoiceRequest{UserId: user.Id, Status: model.InvoiceStatusPending}
		require.NoError(t, model.DB.Create(&invoice).Error)
		for n := range 9 {
			order := &model.TopUp{UserId: user.Id, TradeNo: fmt.Sprintf("timeout-%d", n), PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusSuccess}
			require.NoError(t, order.Insert())
			item := model.InvoiceRequestItem{InvoiceRequestId: invoice.Id, UserId: user.Id, OrderId: order.Id, OrderType: model.PaymentRecordTypeTopUp, TradeNo: order.TradeNo}
			require.NoError(t, model.DB.Create(&item).Error)
		}

		calls := 0
		epayPaymentRefsLoader = func(ctx context.Context, _, _, _, trade string) (model.PaymentReferences, error) {
			calls++
			select {
			case <-time.After(4 * time.Second): // Each individual query fits its 5s timeout.
				return model.PaymentReferences{ProviderTradeNo: "gw-" + trade, ChannelTradeNo: "ali-" + trade, ActualPaymentMethod: "alipay"}, nil
			case <-ctx.Done():
				return model.PaymentReferences{}, ctx.Err()
			}
		}
		ctx, rec := invoicePaymentRefsContext(common.RoleAdminUser, invoice.Id)
		start := time.Now()
		SyncInvoicePaymentRefs(ctx)
		require.Equal(t, 30*time.Second, time.Since(start))
		require.Equal(t, 8, calls)
		var res struct {
			Success bool
			Data    struct {
				Synced   int
				Warnings []string
				Invoice  model.InvoiceRequest
			}
		}
		require.Equal(t, http.StatusOK, rec.Code)
		require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &res))
		require.True(t, res.Success)
		require.Equal(t, 7, res.Data.Synced)
		require.Len(t, res.Data.Warnings, 1)
		require.Contains(t, res.Data.Warnings[0], "整体时限")
		saved, err := model.GetInvoiceRequestDetail(invoice.Id)
		require.NoError(t, err)
		require.Len(t, res.Data.Invoice.Items, 9)
		require.ElementsMatch(t, saved.Items, res.Data.Invoice.Items)
		var committed int64
		require.NoError(t, model.DB.Model(&model.InvoiceRequestItem{}).Where("invoice_request_id = ? AND channel_trade_no <> ?", invoice.Id, "").Count(&committed).Error)
		require.EqualValues(t, 7, committed)
	})
}

func TestSyncInvoicePaymentRefs_PartialFailureWarningIsSafe(t *testing.T) {
	disableInvoicePaymentFee(t)
	setupTopupCallbackTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	user := createTopupCallbackTestUser(t, "invoice-ref-partial")
	good := &model.TopUp{UserId: user.Id, Amount: 100, Money: 88, PaidMoney: 88, PaidCurrency: "CNY", TradeNo: "REF-GOOD", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusSuccess}
	bad := &model.TopUp{UserId: user.Id, Amount: 100, Money: 66, PaidMoney: 66, PaidCurrency: "CNY", TradeNo: "REF-BAD", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusSuccess}
	require.NoError(t, good.Insert())
	require.NoError(t, bad.Insert())
	request, err := model.CreateInvoiceRequest(user.Id, model.CreateInvoiceRequestInput{
		InvoiceContent: operation_setting.DefaultInvoiceContentOptions()[0],
		TitleType:      model.InvoiceTitleTypeCompany,
		Title:          "测试公司",
		TaxNumber:      "TAX-PARTIAL",
		Email:          "invoice-partial@example.com",
		NeedDetailBill: true,
		Orders:         []model.InvoiceOrderRef{{OrderType: model.PaymentRecordTypeTopUp, Id: good.Id}, {OrderType: model.PaymentRecordTypeTopUp, Id: bad.Id}},
	})
	require.NoError(t, err)
	oldLoader := epayPaymentRefsLoader
	t.Cleanup(func() { epayPaymentRefsLoader = oldLoader })
	epayPaymentRefsLoader = func(_ context.Context, _, _, _, tradeNo string) (model.PaymentReferences, error) {
		if tradeNo == good.TradeNo {
			return model.PaymentReferences{ProviderTradeNo: "gateway-good", ChannelTradeNo: "official-good", ActualPaymentMethod: "alipay"}, nil
		}
		return model.PaymentReferences{}, errors.New("https://epay.example.com/api.php?key=secret-key")
	}
	ctx, recorder := invoicePaymentRefsContext(common.RoleAdminUser, request.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), `"synced":1`)
	require.Contains(t, recorder.Body.String(), "上游查单未完成")
	require.NotContains(t, recorder.Body.String(), "secret-key")
	require.Contains(t, recorder.Body.String(), "gateway-good")
	var stored model.InvoiceRequestItem
	require.NoError(t, model.DB.Where("invoice_request_id = ? AND order_id = ?", request.Id, bad.Id).First(&stored).Error)
	require.Empty(t, stored.ChannelTradeNo)
}

func TestSyncInvoicePaymentRefs_ManualTransferWarning(t *testing.T) {
	disableInvoicePaymentFee(t)
	setupTopupCallbackTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	user := createTopupCallbackTestUser(t, "invoice-ref-manual")
	request, err := model.CreateInvoiceRequest(user.Id, model.CreateInvoiceRequestInput{
		InvoiceContent: operation_setting.DefaultInvoiceContentOptions()[0],
		TitleType:      model.InvoiceTitleTypeCompany, Title: "测试公司", TaxNumber: "TAX-MANUAL", Email: "manual@example.com", NeedDetailBill: true,
		ManualTransactions: []model.InvoiceManualTransactionInput{{TradeNo: "BANK-MANUAL", PayerName: "付款方", PayeeName: model.InvoiceManualTransferPayeeName, TransferBankName: "银行", Money: 100, PaidAt: common.GetTimestamp() - 1}},
	})
	require.NoError(t, err)
	ctx, recorder := invoicePaymentRefsContext(common.RoleAdminUser, request.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	require.Contains(t, recorder.Body.String(), "人工转账")
	require.Contains(t, recorder.Body.String(), `"synced":0`)
	require.NotContains(t, recorder.Body.String(), "secret")
}

func TestSyncInvoicePaymentRefsLocalSnapshotAndStripeHistory(t *testing.T) {
	disableInvoicePaymentFee(t)
	setupTopupCallbackTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	u := createTopupCallbackTestUser(t, "history-owner")
	require.NoError(t, model.DB.Model(u).Update("stripe_customer", "cus_history").Error)
	r := model.InvoiceRequest{UserId: u.Id, Status: model.InvoiceStatusInvoiced}
	require.NoError(t, model.DB.Create(&r).Error)
	add := func(trade string, refs model.PaymentReferences) *model.TopUp {
		top := &model.TopUp{TradeNo: trade, UserId: u.Id, Status: common.TopUpStatusSuccess, PaymentMethod: "stripe", ProviderTradeNo: refs.ProviderTradeNo, ChannelTradeNo: refs.ChannelTradeNo, ActualPaymentMethod: refs.ActualPaymentMethod}
		require.NoError(t, top.Insert())
		require.NoError(t, model.DB.Create(&model.InvoiceRequestItem{InvoiceRequestId: r.Id, OrderId: top.Id, OrderType: model.PaymentRecordTypeTopUp, TradeNo: trade, UserId: u.Id}).Error)
		return top
	}
	add("local", model.PaymentReferences{ProviderTradeNo: "ch_local", ActualPaymentMethod: "card"})
	top := add("historic", model.PaymentReferences{})
	lookups := 0
	stripePaymentRefsLoader = func(ctx context.Context, _ string, q stripeRefQuery) (model.PaymentReferences, error) {
		lookups++
		require.Equal(t, stripeRefQuery{Reference: top.TradeNo, Customer: "cus_history"}, q)
		_, ok := ctx.Deadline()
		require.True(t, ok)
		return model.PaymentReferences{ProviderTradeNo: "py_historic", ChannelTradeNo: "wx_official", ActualPaymentMethod: "wechat_pay"}, nil
	}
	ctx, rec := invoicePaymentRefsContext(common.RoleAdminUser, r.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Contains(t, rec.Body.String(), `"synced":2`)
	require.Contains(t, rec.Body.String(), `"warnings":[]`)
	require.Equal(t, 1, lookups)
	var stored model.InvoiceRequestItem
	require.NoError(t, model.DB.Where("trade_no = ?", "local").First(&stored).Error)
	require.Equal(t, "ch_local", stored.ProviderTradeNo)
	require.Empty(t, stored.ChannelTradeNo)
	ctx, rec = invoicePaymentRefsContext(common.RoleAdminUser, r.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Contains(t, rec.Body.String(), `"synced":0`)
	require.Equal(t, 1, lookups)
	require.NoError(t, model.DB.Model(&r).Update("status", model.InvoiceStatusRejected).Error)
	ctx, rec = invoicePaymentRefsContext(common.RoleAdminUser, r.Id)
	SyncInvoicePaymentRefs(ctx)
	require.Contains(t, rec.Body.String(), `"success":false`)
	require.Equal(t, 1, lookups)
}
