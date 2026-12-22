package controller

import (
	"fmt"
	"log"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/Calcium-Ion/go-epay/epay"
	"github.com/gin-gonic/gin"
	"github.com/samber/lo"
	"github.com/shopspring/decimal"
)

func GetTopUpInfo(c *gin.Context) {
	common.OptionMapRWMutex.RLock()
	enableOnlineTopUp := isEpayTopUpEnabled()
	enableStripe := isStripeTopUpEnabled()
	enableCreem := isCreemTopUpEnabled()
	enableWaffo := isWaffoTopUpEnabled()
	enableWaffoPancake := isWaffoPancakeTopUpEnabled()
	creemProducts := setting.CreemProducts
	payMethods := stripeTopUpPayMethods(operation_setting.PayMethods, enableStripe,
		setting.StripeDisplayName, setting.StripeDisplayIcon, setting.StripeMinTopUp)
	snap := operation_setting.GetPaymentSnapshotLocked()
	stripeMinTopUpRaw := setting.StripeMinTopUp
	waffoMinTopUpRaw := setting.WaffoMinTopUp
	waffoPancakeMinTopUpRaw := setting.WaffoPancakeMinTopUp
	common.OptionMapRWMutex.RUnlock()

	for _, method := range payMethods {
		methodType := method["type"]
		if methodType == model.PaymentMethodWaffo || strings.HasPrefix(methodType, "waffo:") {
			continue
		}
		if rawMin := operation_setting.PayMethodMinTopUp(method); rawMin > 0 {
			if scaled, err := scaleTopUpMinAmountWithSnapshot(snap, rawMin); err == nil && scaled > 0 {
				method["effective_min_topup"] = strconv.FormatInt(scaled, 10)
			}
		}
	}

	effectiveMinTopUp, err := scaleTopUpMinAmountWithSnapshot(snap, int64(snap.MinTopUp))
	if err != nil {
		effectiveMinTopUp = int64(snap.MinTopUp)
	}
	effectiveStripeMinTopUp, err := scaleTopUpMinAmountWithSnapshot(snap, int64(stripeMinTopUpRaw))
	if err != nil {
		effectiveStripeMinTopUp = int64(stripeMinTopUpRaw)
	}

	if enableWaffo {
		hasWaffo := false
		for _, method := range payMethods {
			if method["type"] == model.PaymentMethodWaffo {
				hasWaffo = true
				break
			}
		}
		if !hasWaffo {
			payMethods = append(payMethods, map[string]string{
				"name":      "Waffo (Global Payment)",
				"type":      model.PaymentMethodWaffo,
				"color":     "rgba(var(--semi-blue-5), 1)",
				"min_topup": strconv.Itoa(waffoMinTopUpRaw),
			})
		}
	}

	epayUnitPrice := decimal.NewFromFloat(snap.Price)
	if userID := c.GetInt("id"); userID > 0 {
		if group, groupErr := model.GetUserGroup(userID, true); groupErr == nil {
			epayUnitPrice = service.CalculateEpayUnitPriceDecimalFromSnapshot(snap, group)
		}
	}

	data := gin.H{
		"enable_online_topup":        enableOnlineTopUp,
		"enable_stripe_topup":        enableStripe,
		"enable_creem_topup":         enableCreem,
		"enable_waffo_topup":         enableWaffo,
		"enable_waffo_pancake_topup": enableWaffoPancake,
		"waffo_pay_methods": func() interface{} {
			if enableWaffo {
				return setting.GetWaffoPayMethods()
			}
			return nil
		}(),
		"creem_products":             creemProducts,
		"pay_methods":                payMethods,
		"min_topup":                  snap.MinTopUp,
		"effective_min_topup":        effectiveMinTopUp,
		"stripe_min_topup":           stripeMinTopUpRaw,
		"effective_stripe_min_topup": effectiveStripeMinTopUp,
		"waffo_min_topup":            waffoMinTopUpRaw,
		"waffo_pancake_min_topup":    waffoPancakeMinTopUpRaw,
		"usd_exchange_rate":          snap.USDExchangeRate,
		"epay_unit_price":            epayUnitPrice.String(),
		"amount_options":             snap.AmountOptions,
		"discount":                   snap.AmountDiscount,
	}
	common.ApiSuccess(c, data)
}

type EpayRequest struct {
	Amount        int64  `json:"amount"`
	PaymentMethod string `json:"payment_method"`
}

type AmountRequest struct {
	Amount int64 `json:"amount"`
}

func GetEpayClient() *epay.Client {
	common.OptionMapRWMutex.RLock()
	payAddress := operation_setting.PayAddress
	epayId := operation_setting.EpayId
	epayKey := operation_setting.EpayKey
	common.OptionMapRWMutex.RUnlock()
	if payAddress == "" || epayId == "" || epayKey == "" {
		return nil
	}
	withUrl, err := epay.NewClient(&epay.Config{
		PartnerID: epayId,
		Key:       epayKey,
	}, payAddress)
	if err != nil {
		return nil
	}
	return withUrl
}

func getPayMoney(amount int64, group string) float64 {
	return service.CalculateEpayTopUpPayMoney(amount, group)
}

var (
	maxInt64Decimal = decimal.NewFromInt(math.MaxInt64)
	minEpayPayMoney = decimal.NewFromFloat(0.01)
)

func scaleTopUpMinAmountWithSnapshot(snap operation_setting.PaymentSnapshot, units int64) (int64, error) {
	if units <= 0 {
		return 0, nil
	}
	if snap.QuotaDisplayType == operation_setting.QuotaDisplayTypeTokens {
		dMinTopup := decimal.NewFromInt(units)
		dQuotaPerUnit := decimal.NewFromFloat(snap.QuotaPerUnit)
		scaled := dMinTopup.Mul(dQuotaPerUnit).Truncate(0)
		if scaled.IsNegative() || scaled.GreaterThan(maxInt64Decimal) {
			return 0, fmt.Errorf("top-up minimum threshold out of range")
		}
		return scaled.IntPart(), nil
	}
	return units, nil
}

func validateTokensUnitMultiple(snap operation_setting.PaymentSnapshot, amount int64) error {
	if snap.QuotaDisplayType != operation_setting.QuotaDisplayTypeTokens {
		return nil
	}
	dQuotaPerUnit := decimal.NewFromFloat(snap.QuotaPerUnit)
	if !dQuotaPerUnit.IsPositive() {
		return nil
	}
	if !decimal.NewFromInt(amount).Mod(dQuotaPerUnit).IsZero() {
		return fmt.Errorf("充值数量必须为 %s 的整数倍", dQuotaPerUnit.Truncate(0).String())
	}
	return nil
}

func getMinTopupWithSnapshot(snap operation_setting.PaymentSnapshot) int64 {
	scaled, err := scaleTopUpMinAmountWithSnapshot(snap, int64(snap.MinTopUp))
	if err != nil {
		return math.MaxInt64
	}
	return scaled
}

func RequestEpay(c *gin.Context) {
	var req EpayRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "invalid parameters"})
		return
	}
	snap := operation_setting.GetPaymentSnapshot()
	minTopup := getMinTopupWithSnapshot(snap)
	if req.Amount < minTopup {
		c.JSON(200, gin.H{"message": "error", "data": fmt.Sprintf("top-up amount must be at least %d", minTopup)})
		return
	}
	if stepErr := validateTokensUnitMultiple(snap, req.Amount); stepErr != nil {
		c.JSON(200, gin.H{"message": "error", "data": stepErr.Error()})
		return
	}

	payMethod, ok := operation_setting.FindPayMethod(req.PaymentMethod)
	if !ok {
		c.JSON(200, gin.H{"message": "error", "data": "payment method does not exist"})
		return
	}
	rawMethodMin, parseErr := operation_setting.ParsePayMethodMinTopUp(payMethod)
	if parseErr != nil {
		c.JSON(200, gin.H{"message": "error", "data": "支付方式最低充值数量配置异常，请联系管理员"})
		return
	}
	if rawMethodMin > 0 {
		methodMinTopup, scaleErr := scaleTopUpMinAmountWithSnapshot(snap, rawMethodMin)
		if scaleErr != nil {
			c.JSON(200, gin.H{"message": "error", "data": "支付方式最低充值数量配置超出范围，请联系管理员"})
			return
		}
		if req.Amount < methodMinTopup {
			c.JSON(200, gin.H{"message": "error", "data": fmt.Sprintf("该支付方式最低充值数量为 %d", methodMinTopup)})
			return
		}
	}

	id := c.GetInt("id")
	group, err := model.GetUserGroup(id, true)
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "failed to get user group"})
		return
	}
	payMoneyDec := service.CalculateEpayTopUpPayMoneyDecimalFromSnapshot(snap, req.Amount, group)
	if payMoneyDec.LessThan(minEpayPayMoney) {
		c.JSON(200, gin.H{"message": "error", "data": "top-up amount is too low"})
		return
	}
	if minMoney := operation_setting.PayMethodMinMoney(payMethod); minMoney.IsPositive() && payMoneyDec.LessThan(minMoney) {
		c.JSON(200, gin.H{"message": "error", "data": fmt.Sprintf("该支付方式最低实付金额为 ¥%s", minMoney.StringFixed(2))})
		return
	}
	payMoney := payMoneyDec.InexactFloat64()

	callBackAddress := service.GetCallbackAddress()
	returnUrl, err := url.Parse(callBackAddress + "/api/user/epay/return")
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "callback address configuration error"})
		return
	}
	notifyUrl, err := url.Parse(callBackAddress + "/api/user/epay/notify")
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "callback address configuration error"})
		return
	}
	tradeNo := fmt.Sprintf("%s%d", common.GetRandomString(6), time.Now().Unix())
	tradeNo = fmt.Sprintf("USR%dNO%s", id, tradeNo)
	client := GetEpayClient()
	if client == nil {
		c.JSON(200, gin.H{"message": "error", "data": "payment config is not set"})
		return
	}
	uri, params, err := client.Purchase(&epay.PurchaseArgs{
		Type:           req.PaymentMethod,
		ServiceTradeNo: tradeNo,
		Name:           fmt.Sprintf("TUC%d", req.Amount),
		Money:          payMoneyDec.StringFixed(2),
		Device:         epay.PC,
		NotifyUrl:      notifyUrl,
		ReturnUrl:      returnUrl,
	})
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "failed to start payment"})
		return
	}
	amount := req.Amount
	if snap.QuotaDisplayType == operation_setting.QuotaDisplayTypeTokens {
		dAmount := decimal.NewFromInt(int64(amount))
		dQuotaPerUnit := decimal.NewFromFloat(snap.QuotaPerUnit)
		amount = dAmount.Div(dQuotaPerUnit).IntPart()
	}
	topUp := &model.TopUp{
		UserId:              id,
		Amount:              amount,
		Money:               payMoney,
		PaidMoney:           payMoney,
		PaidCurrency:        "CNY",
		PresentmentMoney:    payMoney,
		PresentmentCurrency: "CNY",
		TradeNo:             tradeNo,
		PaymentMethod:       req.PaymentMethod,
		PaymentProvider:     model.PaymentProviderEpay,
		CreateTime:          time.Now().Unix(),
		Status:              common.TopUpStatusPending,
	}
	err = topUp.Insert()
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "failed to create order"})
		return
	}
	c.JSON(200, gin.H{"message": "success", "data": params, "url": uri})
}

// tradeNo lock
var orderLocks sync.Map
var createLock sync.Mutex

// LockOrder tries to lock a trade number in-process.
func LockOrder(tradeNo string) {
	lock, ok := orderLocks.Load(tradeNo)
	if !ok {
		createLock.Lock()
		defer createLock.Unlock()
		lock, ok = orderLocks.Load(tradeNo)
		if !ok {
			lock = new(sync.Mutex)
			orderLocks.Store(tradeNo, lock)
		}
	}
	lock.(*sync.Mutex).Lock()
}

// UnlockOrder releases an in-process lock for a trade number.
func UnlockOrder(tradeNo string) {
	lock, ok := orderLocks.Load(tradeNo)
	if ok {
		lock.(*sync.Mutex).Unlock()
	}
}

func parseEpayCallbackParams(c *gin.Context) (map[string]string, error) {
	if c.Request.Method == http.MethodPost {
		if err := c.Request.ParseForm(); err != nil {
			return nil, err
		}
		params := lo.Reduce(lo.Keys(c.Request.PostForm), func(result map[string]string, key string, index int) map[string]string {
			result[key] = c.Request.PostForm.Get(key)
			return result
		}, map[string]string{})
		if len(params) == 0 {
			return nil, fmt.Errorf("empty callback params")
		}
		return params, nil
	}

	params := lo.Reduce(lo.Keys(c.Request.URL.Query()), func(result map[string]string, key string, index int) map[string]string {
		result[key] = c.Request.URL.Query().Get(key)
		return result
	}, map[string]string{})
	if len(params) == 0 {
		return nil, fmt.Errorf("empty callback params")
	}
	return params, nil
}

func EpayNotify(c *gin.Context) { epayNotify(c, false) }

func EpayReturn(c *gin.Context) { epayReturn(c, false) }

func verifiedEpayCallback(c *gin.Context) (*epay.VerifyRes, bool) {
	params, err := parseEpayCallbackParams(c)
	if err != nil {
		return nil, false
	}
	client := GetEpayClient()
	if client == nil {
		return nil, false
	}
	info, err := client.Verify(params)
	return info, err == nil && info != nil && info.VerifyStatus
}

func epayNotify(c *gin.Context, subscription bool) {
	info, ok := verifiedEpayCallback(c)
	if !ok || info.TradeStatus != epay.StatusTradeSuccess || settleEpayPayment(info, c.ClientIP(), subscription, false) != nil {
		_, _ = c.Writer.Write([]byte("fail"))
		return
	}
	_, _ = c.Writer.Write([]byte("success"))
}

func epayReturn(c *gin.Context, subscription bool) {
	path := "/console/topup?pay="
	if subscription {
		path = "/console/subscription?pay="
	}
	result := "fail"
	if info, ok := verifiedEpayCallback(c); ok {
		if info.TradeStatus != epay.StatusTradeSuccess {
			result = "pending"
		} else if settleEpayPayment(info, c.ClientIP(), subscription, true) == nil {
			result = "success"
		}
	}
	c.Redirect(http.StatusFound, system_setting.ServerAddress+path+result)
}

func settleEpayPayment(info *epay.VerifyRes, ip string, subscription, browserReturn bool) error {
	trade := info.ServiceTradeNo
	LockOrder(trade)
	defer UnlockOrder(trade)
	source := "epay_notify"
	if browserReturn {
		source = "epay_return"
	}
	if subscription {
		source = "subscription_" + source
	}
	amount, _ := strconv.ParseFloat(info.Money, 64)
	payload, err := common.Marshal(info)
	if err != nil {
		return err
	}
	input := service.PaymentCallbackValidationInput{
		TradeNo: trade, PaymentMethod: info.Type, PaymentProvider: model.PaymentProviderEpay,
		ProviderAmount: amount, Source: source, ProviderPayload: string(payload), ProviderPaymentMethod: info.Type,
	}
	refs := model.PaymentReferences{ProviderTradeNo: info.TradeNo, ActualPaymentMethod: info.Type}
	var check service.PaymentCallbackValidationResult
	if subscription {
		check, err = service.ValidateSubscriptionCallback(input)
		if err == nil {
			err = model.CompleteSubscriptionOrderWithPaymentRefs(trade, input.ProviderPayload, info.Type, model.PaymentProviderEpay, refs)
			if err != nil && !check.AlreadyCompleted {
				service.RecordSubscriptionProcessingRiskCase(input, err)
			}
		}
	} else {
		check, err = service.ValidateTopUpCallback(input)
		if err == nil {
			logSource := "epay"
			if browserReturn {
				logSource = "epay_return"
			}
			err = model.CompleteTopUpByTradeNoWithPaymentRefs(trade, logSource, ip, info.Type, model.PaymentProviderEpay, nil, refs)
		}
	}
	if err != nil {
		log.Printf("%s processing failed for order %s", source, trade)
		if !check.AlreadyCompleted {
			return err
		}
	}
	scheduleEpayPaymentRefs(trade, subscription, check.PaymentRefs.Merge(refs))
	return nil
}

func RequestAmount(c *gin.Context) {
	var req AmountRequest
	err := c.ShouldBindJSON(&req)
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "参数错误"})
		return
	}

	snap := operation_setting.GetPaymentSnapshot()
	minTopup := getMinTopupWithSnapshot(snap)
	if req.Amount < minTopup {
		c.JSON(200, gin.H{"message": "error", "data": fmt.Sprintf("充值数量不能小于 %d", minTopup)})
		return
	}
	if stepErr := validateTokensUnitMultiple(snap, req.Amount); stepErr != nil {
		c.JSON(200, gin.H{"message": "error", "data": stepErr.Error()})
		return
	}
	id := c.GetInt("id")
	group, err := model.GetUserGroup(id, true)
	if err != nil {
		c.JSON(200, gin.H{"message": "error", "data": "获取用户分组失败"})
		return
	}
	payMoneyDec, unitPrice := service.CalculateEpayQuoteFromSnapshot(snap, req.Amount, group)
	if payMoneyDec.LessThan(minEpayPayMoney) {
		c.JSON(200, gin.H{"message": "error", "data": "充值金额过低"})
		return
	}
	writePaymentQuoteWithUnitPrice(c, payMoneyDec.InexactFloat64(), "CNY", unitPrice.String())
}

func GetUserTopUps(c *gin.Context) {
	userId := c.GetInt("id")
	pageInfo := common.GetPageQuery(c)
	params := model.TopUpSearchParams{
		Keyword:       c.Query("keyword"),
		Status:        c.Query("status"),
		PaymentMethod: c.Query("payment_method"),
	}

	topups, total, err := model.GetUserTopUpsByParams(userId, params, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(topups)
	common.ApiSuccess(c, pageInfo)
}

// GetAllTopUps returns all platform top-up records for admins.
func GetAllTopUps(c *gin.Context) {
	pageInfo := common.GetPageQuery(c)
	params := model.TopUpSearchParams{
		Keyword:       c.Query("keyword"),
		Username:      c.Query("username"),
		Status:        c.Query("status"),
		PaymentMethod: c.Query("payment_method"),
	}

	topups, total, err := model.GetAllTopUpsByParams(params, pageInfo)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	pageInfo.SetTotal(int(total))
	pageInfo.SetItems(topups)
	common.ApiSuccess(c, pageInfo)
}

type AdminCompleteTopupRequest struct {
	TradeNo string `json:"trade_no"`
}

// AdminCompleteTopUp 管理员补单接口
func AdminCompleteTopUp(c *gin.Context) {
	var req AdminCompleteTopupRequest
	if err := c.ShouldBindJSON(&req); err != nil || req.TradeNo == "" {
		common.ApiErrorMsg(c, "参数错误")
		return
	}

	// 订单级互斥，防止并发补单
	LockOrder(req.TradeNo)
	defer UnlockOrder(req.TradeNo)

	adminExtras := map[string]interface{}{
		"admin_id":       c.GetInt("id"),
		"admin_username": c.GetString("username"),
	}
	if err := model.ManualCompleteTopUp(req.TradeNo, c.ClientIP(), adminExtras); err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, nil)
}
