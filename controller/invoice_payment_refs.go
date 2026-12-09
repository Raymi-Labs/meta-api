package controller

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// SyncInvoicePaymentRefs refreshes missing upstream payment references for the
// system orders included in an invoice request. Upstream failures are returned
// as safe warnings so a partial sync never changes the invoice review state.
func SyncInvoicePaymentRefs(c *gin.Context) {
	if c.GetInt("role") < common.RoleAdminUser {
		c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "无权进行此操作，权限不足"})
		return
	}
	id, err := strconv.Atoi(strings.TrimSpace(c.Param("id")))
	if err != nil || id <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}
	invoice, err := model.GetInvoiceRequestDetail(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if invoice.Status != model.InvoiceStatusPending && invoice.Status != model.InvoiceStatusInvoiced {
		common.ApiErrorMsg(c, "仅支持同步待审核或已开票的发票申请")
		return
	}

	warnings := make([]string, 0)
	if invoice.SourceType == model.InvoiceSourceTypeManualTransfer {
		common.ApiSuccess(c, gin.H{"invoice": invoice, "synced": 0, "warnings": []string{"人工转账申请无需同步支付单号"}})
		return
	}
	synced := 0
	ctx := c.Request.Context()
	for _, item := range invoice.Items {
		if !item.IsSystemPaymentOrder() {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		var topup model.TopUp
		var fresh model.PaymentReferences
		if item.UserId != invoice.UserId || model.DB.First(&topup, "id = ? AND user_id = ?", item.OrderId, invoice.UserId).Error != nil || !item.MatchesPaymentOrder(&topup) {
			warnings = append(warnings, fmt.Sprintf("明细 %d 对应的支付订单不可用", item.Id))
			continue
		}
		known := item.PaymentRefs().Merge(topup.PaymentRefs())
		provider := model.InferPaymentProvider(topup.PaymentProvider, topup.PaymentMethod)
		if needsPaymentLookup(provider, known) {
			var queryErr error
			switch provider {
			case model.PaymentProviderEpay:
				fresh, queryErr = configuredEpayLookup()(ctx, topup.TradeNo)
			case model.PaymentProviderStripe:
				fresh, queryErr = lookupInvoiceStripeRefs(ctx, &topup, item, known)
			default:
				queryErr = errPaymentRefsUnavailable
			}
			if queryErr != nil {
				fresh = model.PaymentReferences{}
				warnings = append(warnings, fmt.Sprintf("明细 %d 上游查单未完成，已保留已有信息", item.Id))
			} else if needsPaymentLookup(provider, known.Merge(fresh)) {
				warnings = append(warnings, fmt.Sprintf("明细 %d 上游尚未提供完整支付信息", item.Id))
			}
		}
		changed, err := model.UpdateInvoiceItemPaymentRefs(invoice.Id, item.Id, fresh)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("明细 %d 写回失败", item.Id))
			continue
		}
		if changed {
			synced++
		}
	}

	updatedInvoice, err := model.GetInvoiceRequestDetail(id)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"invoice": updatedInvoice, "synced": synced, "warnings": warnings})
}

func lookupInvoiceStripeRefs(ctx context.Context, topup *model.TopUp, item model.InvoiceRequestItem, known model.PaymentReferences) (model.PaymentReferences, error) {
	q := stripeRefQuery{Reference: topup.TradeNo}
	switch {
	case strings.HasPrefix(known.ProviderTradeNo, "pi_"):
		q.Intent = known.ProviderTradeNo
	case strings.HasPrefix(known.ProviderTradeNo, "ch_"), strings.HasPrefix(known.ProviderTradeNo, "py_"):
		q.Charge = known.ProviderTradeNo
	case strings.HasPrefix(topup.TradeNo, "sub_cycle_in_"):
		q.Invoice = strings.TrimPrefix(topup.TradeNo, "sub_cycle_")
	default:
		// Subscription checkouts historically saved the event's customer (which
		// can differ from the user's current customer) in the fulfillment payload.
		if item.OrderType == model.PaymentOrderTypeSubscription {
			var order model.SubscriptionOrder
			if err := model.DB.Select("provider_payload").Where("trade_no = ? AND user_id = ?", topup.TradeNo, topup.UserId).Take(&order).Error; err == nil {
				var stored struct {
					Customer string `json:"customer"`
					Session  string `json:"session_id"`
					Intent   string `json:"payment_intent"`
					Invoice  string `json:"invoice"`
				}
				if common.Unmarshal([]byte(order.ProviderPayload), &stored) == nil {
					q.Customer, q.Session, q.Intent, q.Invoice = stored.Customer, stored.Session, stored.Intent, stored.Invoice
				}
			}
		}
		if !q.usable() {
			var u model.User
			if err := model.DB.Select("stripe_customer").First(&u, "id = ?", topup.UserId).Error; err != nil {
				return model.PaymentReferences{}, errPaymentRefsUnavailable
			}
			q.Customer = u.StripeCustomer
		}
	}
	if !q.usable() {
		return model.PaymentReferences{}, errPaymentRefsUnavailable
	}
	return configuredStripeLookup()(ctx, q)
}
