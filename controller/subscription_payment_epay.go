package controller

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
)

type SubscriptionEpayPayRequest struct {
	PlanId           int    `json:"plan_id"`
	PaymentMethod    string `json:"payment_method"`
	PurchaseMode     string `json:"purchase_mode"`
	PurchaseQuantity int    `json:"purchase_quantity"`
	// RenewTargetSubscriptionId 仅在 purchase_mode=renew 时生效。
	RenewTargetSubscriptionId int `json:"renew_target_subscription_id"`
}

func SubscriptionRequestEpay(c *gin.Context) {
	var req SubscriptionEpayPayRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.PlanId <= 0 {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	plan, err := model.GetSubscriptionPlanById(req.PlanId)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if !plan.Enabled {
		common.ApiErrorMsg(c, "套餐未启用")
		return
	}
	if plan.PriceAmount < 0.01 {
		common.ApiErrorMsg(c, "套餐金额过低")
		return
	}
	payMethod, ok := operation_setting.FindPayMethod(req.PaymentMethod)
	if !ok {
		common.ApiErrorMsg(c, "支付方式不存在")
		return
	}

	userId := c.GetInt("id")
	purchaseQuantity, err := normalizeSubscriptionPurchaseQuantity(userId, req.PurchaseQuantity, plan)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	// 续费模式支持手动指定目标订阅；未指定时按规则自动命中（唯一或最早到期）。
	purchaseMode, renewTargetSubId, err := resolveSubscriptionPurchaseModeAndTarget(
		userId, plan.Id, req.PurchaseMode, req.RenewTargetSubscriptionId,
	)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	if err := checkSubscriptionOrderLimits(userId, plan, purchaseMode, purchaseQuantity); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}

	callBackAddress := service.GetCallbackAddress()
	returnUrl, err := url.Parse(callBackAddress + "/api/subscription/epay/return")
	if err != nil {
		common.ApiErrorMsg(c, "回调地址配置错误")
		return
	}
	notifyUrl, err := url.Parse(callBackAddress + "/api/subscription/epay/notify")
	if err != nil {
		common.ApiErrorMsg(c, "回调地址配置错误")
		return
	}

	tradeNo := fmt.Sprintf("%s%d", common.GetRandomString(6), time.Now().Unix())
	tradeNo = fmt.Sprintf("SUBUSR%dNO%s", userId, tradeNo)

	totalMoneyDec := decimal.NewFromFloat(plan.PriceAmount).Mul(decimal.NewFromInt(int64(purchaseQuantity))).Round(2)
	if minMoney := operation_setting.PayMethodMinMoney(payMethod); minMoney.IsPositive() && totalMoneyDec.LessThan(minMoney) {
		common.ApiErrorMsg(c, fmt.Sprintf("该支付方式最低实付金额为 ¥%s", minMoney.StringFixed(2)))
		return
	}
	totalMoney := totalMoneyDec.InexactFloat64()

	client := GetEpayClient()
	if client == nil {
		common.ApiErrorMsg(c, "当前管理员未配置支付信息")
		return
	}

	order := &model.SubscriptionOrder{
		UserId:                    userId,
		PlanId:                    plan.Id,
		Money:                     totalMoney,
		PurchaseQuantity:          purchaseQuantity,
		TradeNo:                   tradeNo,
		PaymentMethod:             req.PaymentMethod,
		PaymentProvider:           model.PaymentProviderEpay,
		PurchaseMode:              purchaseMode,
		RenewTargetSubscriptionId: renewTargetSubId,
		CreateTime:                time.Now().Unix(),
		Status:                    common.TopUpStatusPending,
	}
	if err := order.Insert(); err != nil {
		common.ApiErrorMsg(c, "创建订单失败")
		return
	}
	uri, params, err := client.Purchase(&epay.PurchaseArgs{
		Type:           req.PaymentMethod,
		ServiceTradeNo: tradeNo,
		// Epay signs raw values joined with '&'; normalize only the display name.
		Name:      fmt.Sprintf("SUB:%s x%d", strings.ReplaceAll(plan.Title, "&", "＆"), purchaseQuantity),
		Money:     totalMoneyDec.StringFixed(2),
		Device:    epay.PC,
		NotifyUrl: notifyUrl,
		ReturnUrl: returnUrl,
	})
	if err != nil {
		_ = model.ExpireSubscriptionOrder(tradeNo)
		common.ApiErrorMsg(c, "拉起支付失败")
		return
	}
	c.JSON(http.StatusOK, gin.H{"message": "success", "data": params, "url": uri})
}

func SubscriptionEpayNotify(c *gin.Context) { epayNotify(c, true) }

func SubscriptionEpayReturn(c *gin.Context) { epayReturn(c, true) }
