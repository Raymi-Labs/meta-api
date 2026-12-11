package model

import (
	"math"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setupInviteCommissionTopUpTest(t *testing.T) {
	t.Helper()
	setupInviteCommissionSubscriptionTest(t)

	originEnabled := common.InviterCommissionEnabled
	originRate := common.InviterRechargeCommissionRate
	originSecondLevelRate := common.InviterRechargeSecondLevelCommissionRate
	setInviteCommissionTestPrices(t, 1, 1, 1000)
	t.Cleanup(func() {
		common.InviterCommissionEnabled = originEnabled
		common.InviterRechargeCommissionRate = originRate
		common.InviterRechargeSecondLevelCommissionRate = originSecondLevelRate
	})

	common.InviterCommissionEnabled = true
	common.InviterRechargeCommissionRate = 0.1
	common.InviterRechargeSecondLevelCommissionRate = 0
}

func setInviteCommissionTestPrices(t *testing.T, price, stripeUnitPrice, quotaPerUnit float64) {
	t.Helper()
	oldPrice, oldStripePrice, oldQuota := operation_setting.Price, setting.StripeUnitPrice, common.QuotaPerUnit
	t.Cleanup(func() {
		operation_setting.Price, setting.StripeUnitPrice, common.QuotaPerUnit = oldPrice, oldStripePrice, oldQuota
	})
	operation_setting.Price, setting.StripeUnitPrice, common.QuotaPerUnit = price, stripeUnitPrice, quotaPerUnit
}

func TestEnqueueInviteCommissionFromTopUp_CreatesAndSettlesTwoLevels(t *testing.T) {
	setupInviteCommissionTopUpTest(t)

	originDailyCap := common.InviterCommissionDailyCap
	common.InviterCommissionDailyCap = 0
	common.InviterRechargeSecondLevelCommissionRate = 0.05
	t.Cleanup(func() {
		common.InviterCommissionDailyCap = originDailyCap
	})

	grandparent := createInviteCommissionTestUser(t, "grandparent_topup_two_level", 0)
	parent := createInviteCommissionTestUser(t, "parent_topup_two_level", grandparent.Id)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_two_level", parent.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_two_level_001", 100, 100, 100, common.TopUpStatusSuccess)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))
	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))

	var ledgers []*InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).Order("commission_level asc").Find(&ledgers).Error)
	require.Len(t, ledgers, 2)

	direct := ledgers[0]
	assert.Equal(t, InviteCommissionLevelDirect, direct.CommissionLevel)
	assert.Equal(t, parent.Id, direct.InviterUserId)
	assert.Equal(t, invitee.Id, direct.DirectInviteeUserId)
	assert.Equal(t, 0.1, direct.CommissionRate)
	assert.Equal(t, int64(10000), direct.CommissionQuota)

	indirect := ledgers[1]
	assert.Equal(t, InviteCommissionLevelIndirect, indirect.CommissionLevel)
	assert.Equal(t, grandparent.Id, indirect.InviterUserId)
	assert.Equal(t, parent.Id, indirect.DirectInviteeUserId)
	assert.Equal(t, 0.05, indirect.CommissionRate)
	assert.Equal(t, int64(5000), indirect.CommissionQuota)

	settled, skipped, processed, err := SettleInviteCommissionByBizDate("2099-01-01", 10)
	require.NoError(t, err)
	assert.Equal(t, 2, settled)
	assert.Equal(t, 0, skipped)
	assert.Equal(t, 2, processed)

	var refreshedParent User
	require.NoError(t, DB.First(&refreshedParent, parent.Id).Error)
	assert.Equal(t, int64(10000), refreshedParent.AffQuota)
	assert.Equal(t, int64(10000), refreshedParent.AffHistoryQuota)

	var refreshedGrandparent User
	require.NoError(t, DB.First(&refreshedGrandparent, grandparent.Id).Error)
	assert.Equal(t, int64(5000), refreshedGrandparent.AffQuota)
	assert.Equal(t, int64(5000), refreshedGrandparent.AffHistoryQuota)
}

func TestEnqueueInviteCommissionFromTopUp_AllowsSecondLevelOnly(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	common.InviterRechargeCommissionRate = 0
	common.InviterRechargeSecondLevelCommissionRate = 0.05

	grandparent := createInviteCommissionTestUser(t, "grandparent_topup_second_only", 0)
	parent := createInviteCommissionTestUser(t, "parent_topup_second_only", grandparent.Id)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_second_only", parent.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_second_only_001", 100, 100, 100, common.TopUpStatusSuccess)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))

	var ledgers []*InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).Find(&ledgers).Error)
	require.Len(t, ledgers, 1)
	assert.Equal(t, InviteCommissionLevelIndirect, ledgers[0].CommissionLevel)
	assert.Equal(t, grandparent.Id, ledgers[0].InviterUserId)
}

func TestEnqueueInviteCommissionFromTopUp_SkipsSecondLevelWithoutGrandparent(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	common.InviterRechargeSecondLevelCommissionRate = 0.05

	parent := createInviteCommissionTestUser(t, "parent_topup_no_grandparent", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_no_grandparent", parent.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_no_grandparent_001", 100, 100, 100, common.TopUpStatusSuccess)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))

	var ledgers []*InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).Find(&ledgers).Error)
	require.Len(t, ledgers, 1)
	assert.Equal(t, InviteCommissionLevelDirect, ledgers[0].CommissionLevel)
	assert.Equal(t, parent.Id, ledgers[0].InviterUserId)
}

func TestSettleInviteCommission_AppliesDailyCapPerBeneficiary(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	common.InviterRechargeSecondLevelCommissionRate = 0.05

	originDailyCap := common.InviterCommissionDailyCap
	common.InviterCommissionDailyCap = 7000
	t.Cleanup(func() {
		common.InviterCommissionDailyCap = originDailyCap
	})

	grandparent := createInviteCommissionTestUser(t, "grandparent_topup_cap", 0)
	parent := createInviteCommissionTestUser(t, "parent_topup_cap", grandparent.Id)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_cap", parent.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_cap_two_level_001", 100, 100, 100, common.TopUpStatusSuccess)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))
	settled, skipped, processed, err := SettleInviteCommissionByBizDate(time.Unix(topUp.CompleteTime, 0).Format("2006-01-02"), 10)
	require.NoError(t, err)
	assert.Equal(t, 2, settled)
	assert.Equal(t, 0, skipped)
	assert.Equal(t, 2, processed)

	var refreshedParent User
	require.NoError(t, DB.First(&refreshedParent, parent.Id).Error)
	assert.Equal(t, int64(7000), refreshedParent.AffQuota)

	var refreshedGrandparent User
	require.NoError(t, DB.First(&refreshedGrandparent, grandparent.Id).Error)
	assert.Equal(t, int64(5000), refreshedGrandparent.AffQuota)

	var capStates []*InviteCommissionDailyCapState
	require.NoError(t, DB.Order("inviter_user_id asc").Find(&capStates).Error)
	require.Len(t, capStates, 2)
	settledByInviter := map[int]int64{}
	for _, state := range capStates {
		settledByInviter[state.InviterUserId] = state.SettledQuota
	}
	assert.Equal(t, int64(7000), settledByInviter[parent.Id])
	assert.Equal(t, int64(5000), settledByInviter[grandparent.Id])
}

func TestEnqueueInviteCommissionFromTopUp_SkipsCyclicGrandparent(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	common.InviterRechargeSecondLevelCommissionRate = 0.05

	parent := createInviteCommissionTestUser(t, "parent_topup_cycle", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_cycle", parent.Id)
	require.NoError(t, DB.Model(&User{}).Where("id = ?", parent.Id).Update("inviter_id", invitee.Id).Error)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_cycle_001", 100, 100, 100, common.TopUpStatusSuccess)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))

	var ledgers []*InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).Find(&ledgers).Error)
	require.Len(t, ledgers, 1)
	assert.Equal(t, InviteCommissionLevelDirect, ledgers[0].CommissionLevel)
	assert.Equal(t, parent.Id, ledgers[0].InviterUserId)
}

func TestSettleInviteCommission_SkipsUnavailableInviter(t *testing.T) {
	setupInviteCommissionTopUpTest(t)

	inviter := createInviteCommissionTestUser(t, "inviter_unavailable_settlement", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_unavailable_settlement", inviter.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_unavailable_inviter_001", 100, 100, 100, common.TopUpStatusSuccess)
	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))
	require.NoError(t, DB.Model(&User{}).Where("id = ?", inviter.Id).Update("status", common.UserStatusDisabled).Error)

	settled, skipped, processed, err := SettleInviteCommissionByBizDate("2099-01-01", 10)
	require.NoError(t, err)
	assert.Zero(t, settled)
	assert.Equal(t, 1, skipped)
	assert.Equal(t, 1, processed)

	var ledger InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).First(&ledger).Error)
	assert.Equal(t, InviteCommissionStatusSkipped, ledger.Status)
	assert.Equal(t, InviteCommissionRiskReasonInviterUnavailable, ledger.RiskReason)
	assert.Zero(t, ledger.SettledQuota)
}

func createInviteCommissionTopUp(t *testing.T, userID int, tradeNo string, amount int64, money, paidMoney float64, status string) *TopUp {
	t.Helper()
	topUp := &TopUp{
		UserId:       userID,
		Amount:       amount,
		Money:        money,
		PaidMoney:    paidMoney,
		TradeNo:      tradeNo,
		CreateTime:   common.GetTimestamp(),
		CompleteTime: common.GetTimestamp(),
		Status:       status,
	}
	require.NoError(t, DB.Create(topUp).Error)
	return topUp
}

func TestEnqueueInviteCommissionFromTopUp_UsesPaidMoneyAndDatabaseOrder(t *testing.T) {
	setupInviteCommissionTopUpTest(t)

	inviter := createInviteCommissionTestUser(t, "inviter_topup_paid", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_paid", inviter.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_paid_001", 100, 80, 80, common.TopUpStatusSuccess)

	tampered := &TopUp{
		Id:           topUp.Id,
		UserId:       999999,
		TradeNo:      "tampered_trade_no",
		PaidMoney:    1,
		CompleteTime: 1,
		Status:       common.TopUpStatusSuccess,
	}
	require.NoError(t, EnqueueInviteCommissionFromTopUp(tampered))
	require.NoError(t, EnqueueInviteCommissionFromTopUp(tampered))

	var ledger InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).First(&ledger).Error)
	assert.Equal(t, invitee.Id, ledger.InviteeUserId)
	assert.Equal(t, inviter.Id, ledger.InviterUserId)
	assert.Equal(t, int64(80000), ledger.BaseQuota)
	assert.Equal(t, int64(8000), ledger.CommissionQuota)
	assert.NotEqual(t, int(topUp.Amount*int64(common.QuotaPerUnit)), ledger.BaseQuota)

	var count int64
	require.NoError(t, DB.Model(&InviteCommissionLedger{}).Where("topup_trade_no = ?", topUp.TradeNo).Count(&count).Error)
	assert.EqualValues(t, 1, count)
}

func TestInviteCommissionStripeSettlement(t *testing.T) {
	for _, tc := range []struct {
		trade, paidCurrency, displayCurrency string
		paid, displayed                      float64
		wantBase                             int64
	}{
		{"ref_usd_cny", "USD", "CNY", 3, 20.80, 50_000_000}, // 4% above the equivalent CNY 20
		{"ref_usd", "USD", "", 3, 0, 50_000_000},
		{"ref_usd_hkd", "USD", "HKD", 3, 24, 50_000_000},
		{"ref_usd_zar", "USD", "ZAR", 3, 55, 50_000_000},
		{"ref_discount", "USD", "CNY", 2.25, 15.60, 37_500_000}, // 100 units list for 3 USD
		{"sub_wallet", "HKD", "", 150, 0, 2_500_000_000},        // positive Amount even with a sub prefix
	} {
		t.Run(tc.trade, func(t *testing.T) {
			setupInviteCommissionTopUpTest(t)
			setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
			owner := createInviteCommissionTestUser(t, "stripe_owner", 0)
			buyer := createInviteCommissionTestUser(t, "stripe_buyer", owner.Id)
			order := TopUp{UserId: buyer.Id, Amount: 100, Money: 120, TradeNo: tc.trade,
				PaymentMethod: PaymentMethodStripe, Status: common.TopUpStatusPending}
			require.NoError(t, DB.Create(&order).Error)
			details := TopUpPaymentDetails{PaidMoney: tc.paid, PaidCurrency: tc.paidCurrency,
				PresentmentMoney: tc.displayed, PresentmentCurrency: tc.displayCurrency}
			require.NoError(t, RechargeWithPaymentDetails(order.TradeNo, "", "", details))
			require.NoError(t, RechargeWithPaymentDetails(order.TradeNo, "", "", details))
			setting.StripeUnitPrice = 0 // a versioned snapshot must still pay out
			settled, skipped, processed, err := SettleInviteCommissionByBizDate("2099-01-01", 10)
			require.NoError(t, err)
			require.Equal(t, 1, processed)
			require.Equal(t, 1, settled)
			require.Zero(t, skipped)
			var ledger InviteCommissionLedger
			require.NoError(t, DB.Where("topup_trade_no = ?", tc.trade).First(&ledger).Error)
			require.Equal(t, tc.wantBase, ledger.BaseQuota)
			require.Equal(t, tc.wantBase/10, ledger.SettledQuota)
			require.NoError(t, DB.First(owner, owner.Id).Error)
			require.Equal(t, ledger.SettledQuota, owner.AffQuota)
		})
	}
}

func TestInviteCommissionStripeWalletAutoTopup(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
	require.NoError(t, DB.AutoMigrate(&WalletAutoTopup{}))
	owner := createInviteCommissionTestUser(t, "auto_owner", 0)
	buyer := createInviteCommissionTestUser(t, "auto_buyer", owner.Id)
	rule := WalletAutoTopup{UserID: buyer.Id, State: AutoTopupArmed, PriceID: "test-price", Threshold: 1,
		Quantity: 100, GrantMoney: 100, UnitMinor: 3, Currency: "USD"}
	require.NoError(t, DB.Create(&rule).Error)
	claimed, err := ClaimWalletAutoTopup(buyer.Id, rule.PriceID, 1)
	require.NoError(t, err)
	require.Regexp(t, "^auto_", claimed.Trade)
	require.NoError(t, RechargeWithPaymentDetails(claimed.Trade, "", "", TopUpPaymentDetails{PaidMoney: 3, PaidCurrency: "USD"}))
	var ledger InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", claimed.Trade).First(&ledger).Error)
	require.Equal(t, int64(50_000_000), ledger.BaseQuota)
	require.Equal(t, int64(5_000_000), ledger.CommissionQuota)
}

func TestInviteCommissionStripeSubscriptionMirrorKeepsCNYFallback(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
	owner := createInviteCommissionTestUser(t, "stripe_sub_owner", 0)
	buyer := createInviteCommissionTestUser(t, "stripe_sub_buyer", owner.Id)
	order := TopUp{UserId: buyer.Id, Amount: 0, Money: 3, PaidMoney: 3, PaidCurrency: "CNY",
		PresentmentMoney: 3, PresentmentCurrency: "CNY", PaymentProvider: PaymentProviderStripe,
		PaymentMethod: PaymentMethodStripe, TradeNo: "sub_ref_invite_mirror", Status: common.TopUpStatusSuccess}
	require.NoError(t, DB.Create(&order).Error)
	require.NoError(t, EnqueueInviteCommissionFromTopUp(&order))
	var ledger InviteCommissionLedger
	require.NoError(t, DB.First(&ledger, "topup_trade_no = ?", order.TradeNo).Error)
	require.Equal(t, int64(7_500_000), ledger.BaseQuota)
	require.Equal(t, int64(750_000), ledger.CommissionQuota)
}

func TestEnqueueInviteCommissionFromTopUp_RejectsUnsuccessfulOrders(t *testing.T) {
	setupInviteCommissionTopUpTest(t)

	inviter := createInviteCommissionTestUser(t, "inviter_topup_status", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_status", inviter.Id)
	pending := createInviteCommissionTopUp(t, invitee.Id, "topup_pending_001", 100, 80, 80, common.TopUpStatusPending)
	failed := createInviteCommissionTopUp(t, invitee.Id, "topup_failed_001", 100, 80, 80, common.TopUpStatusFailed)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(pending))
	require.NoError(t, EnqueueInviteCommissionFromTopUp(failed))

	var count int64
	require.NoError(t, DB.Model(&InviteCommissionLedger{}).Count(&count).Error)
	assert.EqualValues(t, 0, count)
}

func TestEnqueueInviteCommissionFromTopUp_LegacyOrderFallsBackToMoney(t *testing.T) {
	setupInviteCommissionTopUpTest(t)

	inviter := createInviteCommissionTestUser(t, "inviter_topup_legacy", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_legacy", inviter.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_legacy_001", 100, 75, 0, common.TopUpStatusSuccess)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(topUp))

	var ledger InviteCommissionLedger
	require.NoError(t, DB.Where("topup_trade_no = ?", topUp.TradeNo).First(&ledger).Error)
	assert.Equal(t, int64(75000), ledger.BaseQuota)
	assert.Equal(t, int64(7500), ledger.CommissionQuota)
}

func TestSettleInviteCommission_ReconcilesLegacyPendingTopUpLedger(t *testing.T) {
	setupInviteCommissionTopUpTest(t)

	originDailyCap := common.InviterCommissionDailyCap
	common.InviterCommissionDailyCap = 0
	t.Cleanup(func() {
		common.InviterCommissionDailyCap = originDailyCap
	})

	inviter := createInviteCommissionTestUser(t, "inviter_topup_reconcile", 0)
	invitee := createInviteCommissionTestUser(t, "invitee_topup_reconcile", inviter.Id)
	topUp := createInviteCommissionTopUp(t, invitee.Id, "topup_reconcile_001", 100, 80, 0, common.TopUpStatusSuccess)
	ledger := &InviteCommissionLedger{
		InviteeUserId:   invitee.Id,
		InviterUserId:   inviter.Id,
		TopupTradeNo:    topUp.TradeNo,
		BizDate:         "2026-01-01",
		BaseQuota:       100000,
		CommissionRate:  0.1,
		CommissionQuota: 10000,
		Status:          InviteCommissionStatusPending,
		CreatedAt:       common.GetTimestamp(),
	}
	require.NoError(t, DB.Create(ledger).Error)

	settled, skipped, processed, err := SettleInviteCommissionByBizDate("2026-01-02", 10)
	require.NoError(t, err)
	assert.Equal(t, 1, settled)
	assert.Equal(t, 0, skipped)
	assert.Equal(t, 1, processed)

	var refreshedLedger InviteCommissionLedger
	require.NoError(t, DB.First(&refreshedLedger, ledger.Id).Error)
	assert.Equal(t, int64(80000), refreshedLedger.BaseQuota)
	assert.Equal(t, int64(8000), refreshedLedger.CommissionQuota)
	assert.Equal(t, int64(8000), refreshedLedger.SettledQuota)

	var refreshedInviter User
	require.NoError(t, DB.First(&refreshedInviter, inviter.Id).Error)
	assert.Equal(t, int64(8000), refreshedInviter.AffQuota)
	assert.Equal(t, int64(8000), refreshedInviter.AffHistoryQuota)
}

func TestInviteCommissionStripeLegacyPending(t *testing.T) {
	for _, tc := range []struct {
		trade    string
		amount   int64
		paid     float64
		currency string
		wantBase int64
	}{
		{"ref_old", 100, 3, "USD", 50_000_000},
		{"sub_wallet_old", 100, 3, "USD", 50_000_000},
		{"sub_ref_old", 0, 3, "CNY", 7_500_000}, // subscription mirror keeps the real CNY basis
		{"ref_missing_paid", 100, 0, "USD", 0},  // even a CNY presentment cannot replace settlement
	} {
		t.Run(tc.trade, func(t *testing.T) {
			setupInviteCommissionTopUpTest(t)
			setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
			inviter := createInviteCommissionTestUser(t, "legacy_owner", 0)
			invitee := createInviteCommissionTestUser(t, "legacy_buyer", inviter.Id)
			order := TopUp{UserId: invitee.Id, Amount: tc.amount, Money: 100, PaidMoney: tc.paid,
				PaidCurrency: tc.currency, PaymentMethod: PaymentMethodStripe, TradeNo: tc.trade, Status: common.TopUpStatusSuccess}
			if tc.paid == 0 {
				order.PresentmentCurrency, order.PresentmentMoney = "CNY", 20.8
			}
			require.NoError(t, DB.Create(&order).Error)
			ledger := InviteCommissionLedger{InviteeUserId: invitee.Id, InviterUserId: inviter.Id, TopupTradeNo: tc.trade,
				BizDate: "2026-01-01", BaseQuota: 100000, CommissionRate: 0.1, CommissionQuota: 10000,
				Status: InviteCommissionStatusPending, CreatedAt: common.GetTimestamp()}
			require.NoError(t, DB.Create(&ledger).Error)
			if tc.trade == "ref_old" {
				// A settings error is recoverable. The source and its old pending award stay intact.
				setting.StripeUnitPrice = 0
				settled, skipped, attempted, err := SettleInviteCommissionByBizDate("2026-01-02", 10)
				require.NoError(t, err)
				require.Equal(t, 1, attempted)
				require.Zero(t, settled+skipped)
				require.NoError(t, DB.First(&ledger, ledger.Id).Error)
				require.Equal(t, InviteCommissionStatusPending, ledger.Status)
				require.Equal(t, 1, ledger.RetryCount)
				setting.StripeUnitPrice = 0.03
				require.NoError(t, DB.Model(&ledger).Update("next_retry_at", 0).Error)
			}
			settled, skipped, processed, err := SettleInviteCommissionByBizDate("2026-01-02", 10)
			require.NoError(t, err)
			require.Equal(t, 1, processed)
			require.NoError(t, DB.First(&ledger, ledger.Id).Error)
			if tc.wantBase == 0 {
				require.Equal(t, 1, skipped)
				require.Equal(t, InviteCommissionStatusSkipped, ledger.Status)
				require.Equal(t, InviteCommissionRiskReasonPaidMoneyMissing, ledger.RiskReason)
			} else {
				require.Equal(t, 1, settled)
				require.Equal(t, tc.wantBase, ledger.BaseQuota)
			}
			require.Equal(t, tc.wantBase/10, ledger.SettledQuota)
		})
	}
}

func TestInviteCommissionStripeSkipsInvalidPaymentOrPricing(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	owner := createInviteCommissionTestUser(t, "invalid_owner", 0)
	buyer := createInviteCommissionTestUser(t, "invalid_buyer", owner.Id)
	for _, tc := range []struct {
		name, currency                     string
		paid, stripeUnit, price, quotaUnit float64
	}{
		{"no_paid", "USD", 0, 0.03, 0.2, 500000},
		{"no_currency", "", 3, 0.03, 0.2, 500000},
		{"bad_currency", "US$", 3, 0.03, 0.2, 500000},
		{"zero_unit", "USD", 3, 0, 0.2, 500000},
		{"negative_unit", "USD", 3, -1, 0.2, 500000},
		{"nan_unit", "USD", 3, math.NaN(), 0.2, 500000},
		{"inf_unit", "USD", 3, math.Inf(1), 0.2, 500000},
		{"zero_price", "USD", 3, 0.03, 0, 500000},
		{"nan_price", "USD", 3, 0.03, math.NaN(), 500000},
		{"zero_quota_unit", "USD", 3, 0.03, 0.2, 0},
		{"negative_quota_unit", "USD", 3, 0.03, 0.2, -1},
		{"nan_quota_unit", "USD", 3, 0.03, 0.2, math.NaN()},
		{"inf_quota_unit", "USD", 3, 0.03, 0.2, math.Inf(1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setInviteCommissionTestPrices(t, tc.price, tc.stripeUnit, tc.quotaUnit)
			order := TopUp{UserId: buyer.Id, Amount: 100, Money: 100, PaymentProvider: PaymentProviderStripe,
				Status: common.TopUpStatusSuccess, TradeNo: tc.name, PaidMoney: tc.paid, PaidCurrency: tc.currency,
				PresentmentMoney: 20.80, PresentmentCurrency: "CNY"}
			require.NoError(t, DB.Create(&order).Error)
			_, ok, err := order.inviteCommissionAmounts(currentInviteCommissionPricing())
			require.False(t, ok)
			if tc.name == "no_paid" || tc.name == "no_currency" || tc.name == "bad_currency" {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, errStripeCommissionPricing)
			}
			require.NoError(t, EnqueueInviteCommissionFromTopUp(&order))
			var count int64
			require.NoError(t, DB.Model(&InviteCommissionLedger{}).Where("topup_trade_no = ?", tc.name).Count(&count).Error)
			require.Zero(t, count)
		})
	}
}
