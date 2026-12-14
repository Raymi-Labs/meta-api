package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/require"
)

func TestInvoiceEmailConcurrentResendAndClaim(test *testing.T) {
	setupInvoiceTestDB(test)
	request := InvoiceRequest{UserId: 1, Status: InvoiceStatusInvoiced, InvoiceFilePath: "original.pdf", InvoiceSendStatus: InvoiceSendStatusFailed}
	require.NoError(test, DB.Create(&request).Error)
	results := make(chan error, 2)
	for _, name := range []string{"first", "second"} {
		go func() {
			snapshot := request
			files := InvoiceEmailAttachments{DetailBillFilePath: name + ".pdf", DetailBillFileName: name + ".pdf"}
			results <- BeginInvoiceEmailResend(&snapshot, name+"@example.test", InvoiceSendStatusQueued, files, InvoiceEmailSelection{SendDetailBill: true})
		}()
	}
	first, second := <-results, <-results
	if first != nil {
		first, second = second, first
	}
	require.NoError(test, first)
	require.ErrorIs(test, second, ErrInvoiceEmailChanged)
	stored, err := GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, InvoiceSendStatusQueued, stored.InvoiceSendStatus)
	require.EqualValues(test, 1, stored.InvoiceSendAttempt)
	require.True(test, stored.SendDetailBill)
	require.False(test, stored.SendServiceConfirmation)
	if stored.InvoiceSentTo == "first@example.test" {
		require.Equal(test, "first.pdf", stored.DetailBillFilePath)
	} else {
		require.Equal(test, "second@example.test", stored.InvoiceSentTo)
		require.Equal(test, "second.pdf", stored.DetailBillFilePath)
	}
	require.ErrorIs(test, UpdateInvoiceEmailAttachments(stored.Id, InvoiceEmailAttachments{DetailBillFilePath: "overwrite.pdf"}), ErrInvoiceEmailChanged)
	_, err = UpdateInvoiceSendStatus(stored.Id, InvoiceSendStatusSent, "")
	require.ErrorIs(test, err, ErrInvoiceEmailChanged)

	type claimResult struct {
		invoice *InvoiceRequest
		err     error
	}
	claims := make(chan claimResult, 2)
	now := common.GetTimestamp()
	for range 2 {
		go func() {
			invoice, claimErr := ClaimInvoiceEmail(now)
			claims <- claimResult{invoice, claimErr}
		}()
	}
	var claimed *InvoiceRequest
	for range 2 {
		claim := <-claims
		require.NoError(test, claim.err)
		if claim.invoice != nil {
			require.Nil(test, claimed)
			claimed = claim.invoice
		}
	}
	require.NotNil(test, claimed)
	require.Equal(test, InvoiceSendStatusSending, claimed.InvoiceSendStatus)
	require.Equal(test, stored.InvoiceSentTo, claimed.InvoiceSentTo)
	require.Equal(test, stored.DetailBillFilePath, claimed.DetailBillFilePath)
	require.Equal(test, now, claimed.InvoiceSendStartedAt)
	other, err := ClaimInvoiceEmail(now + invoiceSendLeaseSeconds)
	require.NoError(test, err)
	require.Nil(test, other)
	expired, err := GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, InvoiceSendStatusUnknown, expired.InvoiceSendStatus)
	require.NotEmpty(test, expired.InvoiceSendError)
	require.NoError(test, BeginInvoiceEmailResend(expired, "new@example.test", InvoiceSendStatusSending, InvoiceEmailAttachments{}, InvoiceEmailSelection{}))
	require.ErrorIs(test, FinishInvoiceEmail(claimed, InvoiceSendStatusSent, ""), ErrInvoiceEmailChanged)
	require.NoError(test, FinishInvoiceEmail(expired, InvoiceSendStatusFailed, "rejected"))
	require.ErrorIs(test, BeginInvoiceEmailResend(&request, "late@example.test", InvoiceSendStatusQueued, InvoiceEmailAttachments{}, InvoiceEmailSelection{}), ErrInvoiceEmailChanged)
	final, err := GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, InvoiceSendStatusFailed, final.InvoiceSendStatus)
	require.Equal(test, "new@example.test", final.InvoiceSentTo)
	require.Zero(test, final.InvoiceSentAt)
	require.False(test, final.SendDetailBill)
	require.Equal(test, stored.DetailBillFilePath, final.DetailBillFilePath)
}
