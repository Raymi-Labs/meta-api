package router

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
)

func TestInvoicePaymentRefsRouteRequiresAdmin(t *testing.T) {
	api := setupTicketAPI(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	owner := api.user("invoice-owner", common.UserStatusEnabled)
	admin := api.user("invoice-admin", common.UserStatusEnabled)
	invoice := model.InvoiceRequest{UserId: owner.Id, SourceType: model.InvoiceSourceTypeManualTransfer}
	require.NoError(t, model.DB.Create(&invoice).Error)
	path := fmt.Sprintf("/api/user/invoices/%d/sync-payment-refs", invoice.Id)
	require.Equal(t, http.StatusUnauthorized, api.call(0, 0, http.MethodPost, path, nil).Code)
	require.Equal(t, http.StatusForbidden, api.call(owner.Id, common.RoleCommonUser, http.MethodPost, path, nil).Code)
	result := api.ok(admin.Id, common.RoleAdminUser, http.MethodPost, path, nil)
	require.EqualValues(t, 0, result.object()["synced"])
}

func TestInvoicePaymentRefsDetailAndSyncContract(t *testing.T) {
	api := setupTicketAPI(t)
	require.NoError(t, model.DB.AutoMigrate(&model.TopUp{}, &model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.InvoiceRequestProductItem{}))
	owner := api.user("invoice-payment-refs-owner", common.UserStatusEnabled)
	admin := api.user("invoice-payment-refs-admin", common.UserStatusEnabled)
	other := api.user("invoice-payment-refs-other", common.UserStatusEnabled)

	order := model.TopUp{
		UserId: owner.Id, TradeNo: "fixture-platform-order", Status: common.TopUpStatusSuccess,
		PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe,
		ProviderTradeNo: "ch_fixture", ChannelTradeNo: "fixture-wallet-transaction", ActualPaymentMethod: "alipay",
	}
	require.NoError(t, order.Insert())
	invoice := model.InvoiceRequest{UserId: owner.Id, SourceType: model.InvoiceSourceTypeSystemOrder, Status: model.InvoiceStatusInvoiced}
	require.NoError(t, model.DB.Create(&invoice).Error)
	item := model.InvoiceRequestItem{
		InvoiceRequestId: invoice.Id, UserId: owner.Id, OrderType: model.PaymentRecordTypeTopUp, OrderId: order.Id,
		TradeNo: order.TradeNo, PaymentMethod: order.PaymentMethod, ProviderTradeNo: "pi_fixture",
	}
	require.NoError(t, model.DB.Create(&item).Error)

	adminPath := fmt.Sprintf("/api/user/invoices/%d", invoice.Id)
	selfPath := fmt.Sprintf("/api/user/invoices/self/%d", invoice.Id)
	checkDetail := func(raw any, provider string) {
		t.Helper()
		detail, ok := raw.(map[string]any)
		require.True(t, ok)
		require.EqualValues(t, invoice.Id, detail["id"])
		require.Equal(t, model.InvoiceStatusInvoiced, detail["status"])
		require.Equal(t, "", detail["invoice_content"], "historical detail and payment sync must preserve the empty snapshot")
		items, ok := detail["items"].([]any)
		require.True(t, ok)
		require.Len(t, items, 1)
		require.Subset(t, items[0], map[string]any{
			"trade_no": order.TradeNo, "payment_method": order.PaymentMethod,
			"provider_trade_no": provider, "channel_trade_no": order.ChannelTradeNo, "actual_payment_method": order.ActualPaymentMethod,
		})
	}
	checkDetail(api.ok(admin.Id, common.RoleAdminUser, http.MethodGet, adminPath, nil).Data, item.ProviderTradeNo)
	checkDetail(api.ok(owner.Id, common.RoleCommonUser, http.MethodGet, selfPath, nil).Data, item.ProviderTradeNo)
	var stored model.InvoiceRequestItem
	require.NoError(t, model.DB.First(&stored, item.Id).Error)
	require.Equal(t, item.PaymentRefs(), stored.PaymentRefs(), "GET only projects missing evidence")

	api.denied(owner.Id, common.RoleCommonUser, http.MethodGet, adminPath, nil)
	api.denied(other.Id, common.RoleCommonUser, http.MethodGet, selfPath, nil)

	data := api.ok(admin.Id, common.RoleAdminUser, http.MethodPost, adminPath+"/sync-payment-refs", nil).object()
	checkDetail(data["invoice"], order.ProviderTradeNo)
	require.EqualValues(t, 1, data["synced"])
	require.Equal(t, []any{}, data["warnings"])
	require.NoError(t, model.DB.First(&stored, item.Id).Error)
	require.Equal(t, order.PaymentRefs(), stored.PaymentRefs())
	checkDetail(api.ok(owner.Id, common.RoleCommonUser, http.MethodGet, selfPath, nil).Data, order.ProviderTradeNo)
}
