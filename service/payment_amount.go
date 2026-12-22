package service

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
)

func CalculateEpayUnitPriceDecimal(group string) decimal.Decimal {
	snap := operation_setting.GetPaymentSnapshot()
	return CalculateEpayUnitPriceDecimalFromSnapshot(snap, group)
}

func CalculateEpayUnitPriceDecimalFromSnapshot(snap operation_setting.PaymentSnapshot, group string) decimal.Decimal {
	topupGroupRatio := common.GetTopupGroupRatio(group)
	if topupGroupRatio == 0 {
		topupGroupRatio = 1
	}
	return decimal.NewFromFloat(snap.Price).Mul(decimal.NewFromFloat(topupGroupRatio))
}

func CalculateEpayQuoteFromSnapshot(snap operation_setting.PaymentSnapshot, amount int64, group string) (decimal.Decimal, decimal.Decimal) {
	dAmount := decimal.NewFromInt(amount)
	if snap.QuotaDisplayType == operation_setting.QuotaDisplayTypeTokens {
		dQuotaPerUnit := decimal.NewFromFloat(snap.QuotaPerUnit)
		dAmount = dAmount.Div(dQuotaPerUnit)
	}

	unitPrice := CalculateEpayUnitPriceDecimalFromSnapshot(snap, group)

	discount := 1.0
	if ds, ok := snap.AmountDiscount[int(amount)]; ok && ds > 0 {
		discount = ds
	}

	payMoney := dAmount.
		Mul(unitPrice).
		Mul(decimal.NewFromFloat(discount)).
		Round(2)
	return payMoney, unitPrice
}

func CalculateEpayTopUpPayMoneyDecimalFromSnapshot(snap operation_setting.PaymentSnapshot, amount int64, group string) decimal.Decimal {
	payMoney, _ := CalculateEpayQuoteFromSnapshot(snap, amount, group)
	return payMoney
}

func CalculateEpayTopUpPayMoneyDecimal(amount int64, group string) decimal.Decimal {
	snap := operation_setting.GetPaymentSnapshot()
	return CalculateEpayTopUpPayMoneyDecimalFromSnapshot(snap, amount, group)
}

func CalculateEpayTopUpPayMoney(amount int64, group string) float64 {
	return CalculateEpayTopUpPayMoneyDecimal(amount, group).InexactFloat64()
}

func CalculateStripeTopUpPayMoney(amount float64, group string) float64 {
	originalAmount := amount
	if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
		amount = amount / common.QuotaPerUnit
	}

	topupGroupRatio := common.GetTopupGroupRatio(group)
	if topupGroupRatio == 0 {
		topupGroupRatio = 1
	}

	discount := 1.0
	if ds, ok := operation_setting.GetPaymentSetting().AmountDiscount[int(originalAmount)]; ok && ds > 0 {
		discount = ds
	}
	return amount * setting.StripeUnitPrice * topupGroupRatio * discount
}
