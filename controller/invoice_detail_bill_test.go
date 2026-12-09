package controller

import (
	"bytes"
	"mime/multipart"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/QuantumNous/new-api/model"
)

func TestBuildInvoiceDetailBillHTMLUsesTransactionProofWording(t *testing.T) {
	html := buildInvoiceDetailBillHTML(&model.InvoiceRequest{
		Id:         7,
		UserId:     29,
		Username:   "zhuhongjun823",
		TotalMoney: 414,
		TotalQuota: 1,
		Title:      "南京信息工程大学",
		TaxNumber:  "12320000466006762K",
		Email:      "csx20020320@126.com",
		Items: []model.InvoiceRequestItem{{
			OrderType:     model.PaymentRecordTypeTopUp,
			OrderId:       23,
			TradeNo:       "2026-04-09",
			PaymentMethod: "alipay",
			Money:         414,
			Amount:        1,
			CompleteTime:  1775702400,
		}},
	})

	for _, want := range []string{
		"曜算平台交易明细证明",
		"用户 zhuhongjun823（用户 ID：29）",
		"于曜算平台存在相关交易记录",
		"支付金额合计人民币 ¥414.00",
		"本《曜算平台交易明细证明》",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("detail bill html missing %q:\n%s", want, html)
		}
	}
	for _, unexpected := range []string{
		"发票申请明细证明",
		"额度合计",
		"发票抬头",
		"南京信息工程大学",
		"12320000466006762K",
		"csx20020320@126.com",
	} {
		if strings.Contains(html, unexpected) {
			t.Fatalf("detail bill html should not contain %q:\n%s", unexpected, html)
		}
	}
}

func TestBuildInvoiceDetailBillHTMLUsesManualTransferWordingAndNoFakeOrderID(t *testing.T) {
	html := buildInvoiceDetailBillHTML(&model.InvoiceRequest{
		Id:         8,
		UserId:     30,
		Username:   "manual-user",
		SourceType: model.InvoiceSourceTypeManualTransfer,
		TotalMoney: 1000,
		Items: []model.InvoiceRequestItem{{
			SourceType:       model.InvoiceSourceTypeManualTransfer,
			OrderType:        model.InvoiceOrderTypeManualTransfer,
			TradeNo:          "BANK-001",
			PaymentMethod:    model.InvoicePaymentMethodBankTransfer,
			Money:            1000,
			PayerName:        "付款测试公司",
			PayeeName:        "收款测试公司",
			TransferBankName: "测试银行",
			CompleteTime:     1775702400,
		}},
	})

	for _, want := range []string{
		"转账",
		"申请人提交的银行转账凭证及平台审核结果",
		"付款测试公司",
		"收款测试公司",
		"付款测试公司 → 收款测试公司",
		"银行转账（测试银行）",
		"BANK-001",
		"不会据此自动增加或扣减用户钱包余额",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("manual detail bill html missing %q:\n%s", want, html)
		}
	}
	for _, unexpected := range []string{
		"平台订单 ID",
		">0</td>",
		"平台系统记录的交易明细如下",
		"公对公",
	} {
		if strings.Contains(html, unexpected) {
			t.Fatalf("manual detail bill html should not contain %q:\n%s", unexpected, html)
		}
	}
}

func TestParseInvoiceEmailPayloadIncludesRecipient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest("POST", "/", strings.NewReader(`{"invoice_sent_to":"new@example.com"}`))
	request.Header.Set("Content-Type", "application/json")
	context.Request = request

	payload, err := parseInvoiceEmailPayload(context)
	if err != nil {
		t.Fatalf("parseInvoiceEmailPayload() error = %v", err)
	}
	if payload.InvoiceSentTo != "new@example.com" {
		t.Fatalf("InvoiceSentTo = %q, want %q", payload.InvoiceSentTo, "new@example.com")
	}
}

func TestParseInvoiceEmailPayloadIncludesMultipartRecipient(t *testing.T) {
	gin.SetMode(gin.TestMode)
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	if err := writer.WriteField("invoice_sent_to", "new@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	request := httptest.NewRequest("POST", "/", body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	context.Request = request

	payload, err := parseInvoiceEmailPayload(context)
	if err != nil {
		t.Fatalf("parseInvoiceEmailPayload() error = %v", err)
	}
	if payload.InvoiceSentTo != "new@example.com" {
		t.Fatalf("InvoiceSentTo = %q, want %q", payload.InvoiceSentTo, "new@example.com")
	}
}

func TestInvoiceDetailBillPaymentRefsAndActualMethod(t *testing.T) {
	html := buildInvoiceDetailBillHTML(&model.InvoiceRequest{
		Id:         9,
		UserId:     31,
		Username:   "stripe-user",
		TotalMoney: 88,
		Items: []model.InvoiceRequestItem{{
			OrderType:           model.PaymentRecordTypeTopUp,
			OrderId:             41,
			TradeNo:             "platform-ref-41",
			ProviderTradeNo:     "ch_123",
			ChannelTradeNo:      "wx-official-456",
			ActualPaymentMethod: "wechat_pay",
			PaymentMethod:       model.PaymentMethodStripe,
			Money:               88,
			CompleteTime:        1775702400,
		}},
	})
	for _, want := range []string{
		"微信支付（Stripe）",
		"微信支付交易单号：wx-official-456",
		"Stripe 单号：ch_123",
		"平台订单号：platform-ref-41",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("detail bill html missing %q:\n%s", want, html)
		}
	}
}

func TestInvoiceDetailBillPaymentLabelsAndEscaping(t *testing.T) {
	for method, want := range map[string]string{"wechat_pay": "微信支付（Stripe）", "alipay": "支付宝（Stripe）", "card": "银行卡（Stripe）", "": "Stripe"} {
		item := model.InvoiceRequestItem{PaymentMethod: "stripe", ActualPaymentMethod: method}
		if got := invoiceDetailBillPaymentLabelForItem(item); got != want {
			t.Errorf("payment method %q: got %q, want %q", method, got, want)
		}
	}
	item := model.InvoiceRequestItem{OrderType: model.PaymentRecordTypeTopUp, OrderId: 8, PaymentMethod: "wxpay", ActualPaymentMethod: "alipay", ChannelTradeNo: "official<id>", ProviderTradeNo: "gate&way", TradeNo: "platform"}
	html := buildInvoiceDetailBillHTML(&model.InvoiceRequest{Items: []model.InvoiceRequestItem{item}})
	for _, want := range []string{"微信支付交易单号：official&lt;id&gt;", "商户单号：gate&amp;way", "平台订单号：platform", "支付宝"} {
		if !strings.Contains(html, want) {
			t.Errorf("missing %q", want)
		}
	}
}

func TestInvoiceDetailBillCodeLabelsAndDeduplication(t *testing.T) {
	for _, tc := range []struct{ method, actual, channel, provider, platform, want string }{
		{"stripe", " ALIPAY ", " same-id ", "same-id", "same-id", "支付宝交易号：same-id"},
		{"stripe", "card", "third-party", "ch_123", "ch_123", "第三方交易单号：third-party\nStripe 单号：ch_123"},
		{"alipay", "", "ali", "gateway", "ali", "支付宝交易号：ali\n商户单号：gateway"},
		{"wxpay", "", "wx", "", "platform", "微信支付交易单号：wx\n平台订单号：platform"},
		{"stripe", "", "", "", "platform", "platform"},
	} {
		item := model.InvoiceRequestItem{OrderId: 9, PaymentMethod: tc.method, ActualPaymentMethod: tc.actual, ChannelTradeNo: tc.channel, ProviderTradeNo: tc.provider, TradeNo: tc.platform}
		require.Equal(t, tc.want, invoiceDetailBillCode(item))
	}
}
