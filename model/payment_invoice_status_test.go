package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestPaymentInvoiceStatusMatchesOwnerTypeAndOrder(t *testing.T) {
	setupInvoiceTestDB(t)
	u := createPaymentRecordTestUser(t, "invoice-owner")
	other := createPaymentRecordTestUser(t, "another-owner")
	add := func(user, order int, kind, status string) {
		invoice := &InvoiceRequest{UserId: user, Status: status}
		require.NoError(t, DB.Create(invoice).Error)
		require.NoError(t, DB.Create(&InvoiceRequestItem{UserId: user, InvoiceRequestId: invoice.Id, OrderId: order, OrderType: kind}).Error)
	}
	add(u.Id, 300, PaymentRecordTypeTopUp, InvoiceStatusInvoiced)
	add(u.Id, 300, PaymentRecordTypeTopUp, InvoiceStatusRejected)
	add(u.Id, 300, PaymentRecordTypeSellableTokenPurchase, InvoiceStatusRejected)
	add(u.Id, 300, PaymentRecordTypeSellableTokenPurchase, InvoiceStatusPending)
	add(other.Id, 301, PaymentRecordTypeTopUp, InvoiceStatusInvoiced)
	add(u.Id, 302, PaymentOrderTypeSubscription, InvoiceStatusRejected)
	// 打开历史支付时，匹配的发票可能早已不在最新 100 条内。
	for i := 1; i <= 101; i++ {
		add(u.Id, i, PaymentRecordTypeTopUp, InvoiceStatusPending)
	}
	record := func(id int, kind string) *PaymentRecord {
		return &PaymentRecord{Id: id, UserId: u.Id, OrderType: kind, Status: common.TopUpStatusSuccess}
	}
	rows := []*PaymentRecord{
		record(300, PaymentRecordTypeTopUp),
		record(300, PaymentRecordTypeSellableTokenPurchase),
		record(301, PaymentRecordTypeTopUp),
		record(302, PaymentOrderTypeSubscription),
		record(302, PaymentRecordTypeTopUp),
		record(300, PaymentRecordTypeTopUp),
	}
	rows[5].Status = common.TopUpStatusPending
	require.NoError(t, FillPaymentInvoiceStatuses(rows))
	for i, want := range []string{InvoiceStatusInvoiced, InvoiceStatusPending, "", InvoiceStatusRejected, ""} {
		require.NotNil(t, rows[i].InvoiceStatus)
		require.Equal(t, want, *rows[i].InvoiceStatus)
	}
	require.Nil(t, rows[5].InvoiceStatus)
	require.NoError(t, FillPaymentInvoiceStatuses(nil))
}
