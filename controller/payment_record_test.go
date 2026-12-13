package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestPaymentRecordInvoiceStatusOptInAndScope(t *testing.T) {
	setupTopupCallbackTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.SellableTokenProduct{}, &model.SellableTokenOrder{}, &model.SellableTokenIssuance{}))
	user := createTopupCallbackTestUser(t, "invoice-user")
	other := createTopupCallbackTestUser(t, "invoice-other")
	for _, u := range []*model.User{user, other} {
		order := &model.TopUp{UserId: u.Id, Amount: 200, Money: 200, Status: common.TopUpStatusSuccess, TradeNo: "PAY-" + u.Username, CreateTime: common.GetTimestamp()}
		require.NoError(t, order.Insert())
		if u.Id == user.Id {
			invoice := &model.InvoiceRequest{UserId: u.Id, Status: model.InvoiceStatusPending, Title: "private-invoice-title"}
			require.NoError(t, model.DB.Create(invoice).Error)
			item := &model.InvoiceRequestItem{UserId: u.Id, InvoiceRequestId: invoice.Id, OrderType: model.PaymentRecordTypeTopUp, OrderId: order.Id}
			require.NoError(t, model.DB.Create(item).Error)
		}
	}
	page := func(handler gin.HandlerFunc, url string) string {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, url, nil)
		ctx.Set("id", user.Id)
		handler(ctx)
		require.Equal(t, http.StatusOK, recorder.Code)
		body := recorder.Body.String()
		require.Contains(t, body, `"success":true`)
		require.NotContains(t, body, "private-invoice-title")
		return body
	}
	const path = "/api/user/payment-records"
	require.NotContains(t, page(GetUserPaymentRecords, path+"/self"), "invoice_status")
	own := page(GetUserPaymentRecords, path+"/self?include_invoice_status=1&username=invoice-other")
	require.Contains(t, own, `"invoice_status":"pending"`)
	require.NotContains(t, own, "PAY-invoice-other")
	admin := page(GetAllPaymentRecords, path+"?include_invoice_status=1")
	require.Contains(t, admin, `"invoice_status":"pending"`)
	require.Contains(t, admin, `"invoice_status":""`)
	require.Contains(t, admin, "PAY-invoice-other")
}

func TestEligibleInvoiceOrdersPreferClickedOrderWithinUserScope(t *testing.T) {
	setupTopupCallbackTestDB(t)
	require.NoError(t, model.DB.AutoMigrate(&model.InvoiceRequest{}, &model.InvoiceRequestItem{}, &model.SellableTokenProduct{}, &model.SellableTokenOrder{}, &model.SellableTokenIssuance{}))
	user := createTopupCallbackTestUser(t, "owner-a")
	other := createTopupCallbackTestUser(t, "owner-b")
	create := func(userID int, tradeNo string, created int64) int {
		row := &model.TopUp{UserId: userID, Amount: 200, Money: 50, PaidMoney: 50, PaidCurrency: "CNY", Status: common.TopUpStatusSuccess, TradeNo: tradeNo, CreateTime: created}
		require.NoError(t, row.Insert())
		return row.Id
	}
	first := create(user.Id, "old-invoice-order", 100)
	last := create(user.Id, "latest-invoice-order", 200)
	unrelated := create(other.Id, "other-invoice-order", 300)
	wantTotal := 2
	read := func(preferred int, kind string, page int) int {
		recorder := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(recorder)
		ctx.Request = httptest.NewRequest(http.MethodGet, fmt.Sprintf("/api/user/invoices/eligible-orders?p=%d&page_size=1&preferred_order_id=%d&preferred_order_type=%s", page, preferred, kind), nil)
		ctx.Set("id", user.Id)
		GetEligibleInvoiceOrders(ctx)
		var res struct {
			Success bool `json:"success"`
			Data    struct {
				Total int                   `json:"total"`
				Items []model.PaymentRecord `json:"items"`
			} `json:"data"`
		}
		require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &res))
		require.True(t, res.Success, recorder.Body.String())
		require.Equal(t, wantTotal, res.Data.Total)
		require.Len(t, res.Data.Items, 1)
		return res.Data.Items[0].Id
	}
	require.Equal(t, last, read(0, "", 1))
	require.Equal(t, last, read(unrelated, "topup", 1))
	require.Equal(t, last, read(first, "subscription", 1))
	require.Equal(t, first, read(first, "topup", 1))
	require.Equal(t, last, read(first, "topup", 2))
	invoice := model.InvoiceRequest{UserId: user.Id, Status: model.InvoiceStatusPending}
	require.NoError(t, model.DB.Create(&invoice).Error)
	require.NoError(t, model.DB.Create(&model.InvoiceRequestItem{InvoiceRequestId: invoice.Id, UserId: user.Id, OrderType: model.PaymentRecordTypeTopUp, OrderId: first}).Error)
	wantTotal = 1
	require.Equal(t, last, read(first, "topup", 1))
}
