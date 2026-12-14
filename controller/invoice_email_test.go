package controller

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestInvoiceAsyncApprovalBeforeSMTPReply(test *testing.T) {
	request := setupInvoiceAttachmentTest(test)
	database, err := model.DB.DB()
	require.NoError(test, err)
	database.SetMaxOpenConns(1)
	replies := make(chan string, 1)
	messages := captureInvoiceSMTPWithReplies(test, replies)
	select {
	case <-invoiceEmailWakeup:
	default:
	}
	worker := make(chan error, 1)
	go func() {
		select {
		case <-invoiceEmailWakeup:
			worker <- processInvoiceEmails()
		case <-time.After(3 * time.Second):
			worker <- fmt.Errorf("no invoice email wakeup")
		}
		close(worker)
	}()
	defer func() {
		close(replies)
		<-worker
	}()
	fields := map[string]string{"async_email": "true", "send_email": "true", "send_detail_bill": "true"}
	files := map[string]string{"invoice_file": "%PDF-1.4 invoice", "detail_bill_file": "%PDF-1.4 detail"}
	context, recorder := invoiceAttachmentContext(test, request.Id, fields, files)
	started := time.Now()
	ApproveInvoiceRequest(context)
	elapsed := time.Since(started)
	success, message, approved := invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	require.Equal(test, model.InvoiceStatusInvoiced, approved.Status)
	require.Equal(test, model.InvoiceSendStatusQueued, approved.InvoiceSendStatus)
	require.Less(test, elapsed, 2*time.Second)
	require.NotContains(test, recorder.Body.String(), "invoice_send_attempt")
	require.NotContains(test, recorder.Body.String(), "invoice_send_detail_bill")
	require.Equal(test, map[string]string{"invoice_file.pdf": files["invoice_file"], "detail_bill_file.pdf": files["detail_bill_file"]}, invoiceMIMEAttachments(test, messages))
	stored, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusSending, stored.InvoiceSendStatus)
	require.Zero(test, stored.InvoiceSentAt)
	test.Logf("approval returned in %v, SMTP final reply still held", elapsed)
	for _, async := range []string{"true", "false"} {
		duplicate, response := invoiceAttachmentContext(test, request.Id, map[string]string{"async_email": async}, nil)
		ResendInvoiceEmail(duplicate)
		ok, rejection, _ := invoiceAttachmentResponse(test, response)
		require.False(test, ok)
		require.Equal(test, model.ErrInvoiceEmailBusy.Error(), rejection)
	}
	replies <- "250 accepted"
	require.NoError(test, <-worker)
	stored, err = model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusSent, stored.InvoiceSendStatus)
	require.Positive(test, stored.InvoiceSentAt)
	require.Empty(test, messages)
}

func TestInvoiceAsyncResendSelectionAndOutcomes(test *testing.T) {
	request := setupInvoiceAttachmentTest(test)
	originalLogDB, originalRedis := model.LOG_DB, common.RedisEnabled
	model.LOG_DB, common.RedisEnabled = model.DB, false
	test.Cleanup(func() { model.LOG_DB, common.RedisEnabled = originalLogDB, originalRedis })
	require.NoError(test, model.LOG_DB.AutoMigrate(&model.Log{}))
	replies := make(chan string, 3)
	replies <- "550 rejected"
	replies <- ""
	replies <- "250 accepted"
	messages := captureInvoiceSMTPWithReplies(test, replies)
	fields := map[string]string{"async_email": "true", "send_detail_bill": "true", "send_service_confirmation": "true"}
	files := map[string]string{"invoice_file": "%PDF-1.4 original", "detail_bill_file": "%PDF-1.4 detail", "service_confirmation_file": "%PDF-1.4 products"}
	context, recorder := invoiceAttachmentContext(test, request.Id, fields, files)
	ApproveInvoiceRequest(context)
	success, message, approved := invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	require.Equal(test, model.InvoiceSendStatusQueued, approved.InvoiceSendStatus)
	context, recorder = invoiceAttachmentContext(test, request.Id, nil, nil)
	ResendInvoiceEmail(context)
	success, message, _ = invoiceAttachmentResponse(test, recorder)
	require.False(test, success)
	require.Equal(test, model.ErrInvoiceEmailBusy.Error(), message)
	require.Empty(test, messages)
	select {
	case <-invoiceEmailWakeup:
	default:
		test.Fatal("no invoice email wakeup")
	}
	require.NoError(test, processInvoiceEmails())
	require.Len(test, invoiceMIMEAttachments(test, messages), 3)
	failed, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusFailed, failed.InvoiceSendStatus)
	require.Contains(test, failed.InvoiceSendError, "550")
	require.FileExists(test, failed.DetailBillFilePath)
	require.FileExists(test, failed.ServiceConfirmationFilePath)
	require.NoError(test, processInvoiceEmails())
	require.Empty(test, messages)

	fields = map[string]string{"async_email": "true", "send_detail_bill": "true", "invoice_sent_to": "new@EXAMPLE.test"}
	context, recorder = invoiceAttachmentContext(test, request.Id, fields, map[string]string{"detail_bill_file": "%PDF-1.4 replacement"})
	ResendInvoiceEmail(context)
	success, message, queued := invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	require.Equal(test, model.InvoiceSendStatusQueued, queued.InvoiceSendStatus)
	require.Equal(test, "new@example.test", queued.InvoiceSentTo)
	require.Empty(test, queued.InvoiceSendError)
	require.Zero(test, queued.InvoiceSentAt)
	var log model.Log
	require.NoError(test, model.LOG_DB.Where("type = ?", model.LogTypeManage).First(&log).Error)
	require.Contains(test, log.Other, "new@example.test")
	require.Contains(test, log.Other, request.Email)
	require.NoError(test, processInvoiceEmails())
	require.Equal(test, map[string]string{"invoice_file.pdf": files["invoice_file"], "detail_bill_file.pdf": "%PDF-1.4 replacement"}, invoiceMIMEAttachments(test, messages))
	unknown, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusUnknown, unknown.InvoiceSendStatus)
	require.Equal(test, failed.ServiceConfirmationFilePath, unknown.ServiceConfirmationFilePath)
	require.NotEqual(test, failed.DetailBillFilePath, unknown.DetailBillFilePath)
	require.FileExists(test, unknown.DetailBillFilePath)
	require.NoError(test, processInvoiceEmails())
	require.Empty(test, messages)

	context, recorder = invoiceAttachmentContext(test, request.Id, map[string]string{"async_email": "true", "send_service_confirmation": "true"}, nil)
	ResendInvoiceEmail(context)
	success, message, queued = invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	require.Equal(test, "new@example.test", queued.InvoiceSentTo)
	require.NoError(test, processInvoiceEmails())
	require.Equal(test, map[string]string{"invoice_file.pdf": files["invoice_file"], "service_confirmation_file.pdf": files["service_confirmation_file"]}, invoiceMIMEAttachments(test, messages))
	sent, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusSent, sent.InvoiceSendStatus)
	require.Equal(test, approved.ReviewedAt, sent.ReviewedAt)
	require.Empty(test, sent.InvoiceSendError)
	status, _ := invoiceEmailOutcome(os.ErrDeadlineExceeded)
	require.Equal(test, model.InvoiceSendStatusFailed, status)
	status, _ = invoiceEmailOutcome(&common.SMTPOutcomeUnknown{Err: os.ErrDeadlineExceeded})
	require.Equal(test, model.InvoiceSendStatusUnknown, status)
}

func TestInvoiceAsyncMissingPDFBeforeSend(test *testing.T) {
	request := setupInvoiceAttachmentTest(test)
	messages := captureInvoiceSMTP(test)
	context, recorder := invoiceAttachmentContext(test, request.Id,
		map[string]string{"async_email": "true"}, map[string]string{"invoice_file": "%PDF-1.4 original"})
	ApproveInvoiceRequest(context)
	success, message, _ := invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	stored, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.NoError(test, os.Remove(stored.InvoiceFilePath))
	require.NoError(test, processInvoiceEmails())
	stored, err = model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusFailed, stored.InvoiceSendStatus)
	require.Contains(test, stored.InvoiceSendError, "发票 PDF")
	require.NotContains(test, stored.InvoiceSendError, stored.InvoiceFilePath)
	require.Empty(test, messages)
}

func TestInvoiceEmailSkipsUnsentAndLegacyPending(test *testing.T) {
	request := setupInvoiceAttachmentTest(test)
	messages := captureInvoiceSMTP(test)
	context, recorder := invoiceAttachmentContext(test, request.Id,
		map[string]string{"send_email": "false", "async_email": "true", "send_detail_bill": "true"},
		map[string]string{"invoice_file": "%PDF-1.4 original"})
	ApproveInvoiceRequest(context)
	success, message, approved := invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	require.Empty(test, approved.InvoiceSendStatus)
	require.NoError(test, processInvoiceEmails())
	stored, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Zero(test, stored.InvoiceSendAttempt)
	require.FileExists(test, stored.InvoiceFilePath)
	require.NoError(test, model.DB.Model(stored).Update("invoice_send_status", model.InvoiceSendStatusPending).Error)
	require.NoError(test, processInvoiceEmails())
	require.Empty(test, messages)
	require.NoError(test, os.Remove(stored.InvoiceFilePath))
	context, recorder = invoiceAttachmentContext(test, request.Id, map[string]string{"async_email": "true"}, nil)
	ResendInvoiceEmail(context)
	success, message, _ = invoiceAttachmentResponse(test, recorder)
	require.False(test, success)
	require.Contains(test, message, "发票 PDF")
	require.NotContains(test, message, stored.InvoiceFilePath)
	stored, err = model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusPending, stored.InvoiceSendStatus)
}

func TestInvoiceAsyncEmailValidatesBeforeAndAfterQueue(test *testing.T) {
	request := setupInvoiceAttachmentTest(test)
	messages := captureInvoiceSMTP(test)
	fields := map[string]string{"async_email": "true", "send_detail_bill": "true", "invoice_sent_to": "invalid"}
	files := map[string]string{"invoice_file": "%PDF-1.4 original", "detail_bill_file": "%PDF-1.4 detail"}
	context, recorder := invoiceAttachmentContext(test, request.Id, fields, files)
	ApproveInvoiceRequest(context)
	success, message, _ := invoiceAttachmentResponse(test, recorder)
	require.False(test, success)
	require.Contains(test, message, "邮箱")
	paths, err := filepath.Glob("data/invoices/*/*/*.pdf")
	require.NoError(test, err)
	require.Empty(test, paths)
	delete(fields, "invoice_sent_to")
	context, recorder = invoiceAttachmentContext(test, request.Id, fields, files)
	ApproveInvoiceRequest(context)
	success, message, _ = invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	stored, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.NoError(test, os.Remove(stored.DetailBillFilePath))
	require.NoError(test, processInvoiceEmails())
	stored, err = model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusFailed, stored.InvoiceSendStatus)
	require.NotContains(test, stored.InvoiceSendError, stored.DetailBillFilePath)
	require.FileExists(test, stored.InvoiceFilePath)
	require.Empty(test, messages)
}

func TestInvoiceAsyncEmailLostDatabaseReceipt(test *testing.T) {
	request := setupInvoiceAttachmentTest(test)
	messages := captureInvoiceSMTP(test)
	context, recorder := invoiceAttachmentContext(test, request.Id,
		map[string]string{"async_email": "true", "send_detail_bill": "true"},
		map[string]string{"invoice_file": "%PDF-1.4 invoice", "detail_bill_file": "%PDF-1.4 detail"})
	ApproveInvoiceRequest(context)
	success, message, _ := invoiceAttachmentResponse(test, recorder)
	require.True(test, success, message)
	writeFailure := fmt.Errorf("receipt update unavailable")
	require.NoError(test, model.DB.Callback().Update().Before("gorm:update").Register("invoice_receipt_failure", func(transaction *gorm.DB) {
		updates, _ := transaction.Statement.Dest.(map[string]interface{})
		if updates["invoice_send_status"] == model.InvoiceSendStatusSent {
			transaction.AddError(writeFailure)
		}
	}))
	require.ErrorIs(test, processInvoiceEmails(), writeFailure)
	require.Len(test, invoiceMIMEAttachments(test, messages), 2)
	claimed, err := model.ClaimInvoiceEmail(common.GetTimestamp() + 300)
	require.NoError(test, err)
	require.Nil(test, claimed)
	stored, err := model.GetInvoiceRequestDetail(request.Id)
	require.NoError(test, err)
	require.Equal(test, model.InvoiceSendStatusUnknown, stored.InvoiceSendStatus)
	require.FileExists(test, stored.InvoiceFilePath)
	require.FileExists(test, stored.DetailBillFilePath)
	require.NoError(test, processInvoiceEmails())
	require.Empty(test, messages)
}
