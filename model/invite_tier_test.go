package model

import (
	"fmt"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupTierTest(t *testing.T) {
	setupInviteCommissionTopUpTest(t)
	original := common.GetInviteTierSettings()
	t.Cleanup(func() { require.NoError(t, common.SetInviteTierSettings(original)) })
	settings := original
	settings.Enabled = true
	require.NoError(t, common.SetInviteTierSettings(settings))
	require.NoError(t, DB.AutoMigrate(&PromoterProfile{}, &InviteeQualification{}, &InviteCommissionAllocation{}, &QualifiedBonusOnceGuard{}, &SecondLevelMonthlyUsage{}, &Department{}, &DepartmentMember{}, &PromoterIdentity{}, &InviteRiskSignal{}, &InviteSubject{}, &PaymentRiskCase{}, &InviteCommissionStatement{}, &InviteCommissionDebt{}, &InvitePoolMonth{}, &InvitePoolCarry{}, &PromoterApplication{}, &InviteEarlyPayout{}, &InviteRebind{}, &InviteAdminAction{}))
}
func TestInviteTierMatrixAndReplay(t *testing.T) {
	for x := 0; x < 6; x++ {
		for y := 0; y < 6; y++ {
			t.Run(fmt.Sprintf("%d_%d", x, y), func(t *testing.T) {
				setupTierTest(t)
				leader := createInviteCommissionTestUser(t, "leader", 0)
				second := createInviteCommissionTestUser(t, "second", 0)
				first := createInviteCommissionTestUser(t, "first", second.Id)
				buyer := createInviteCommissionTestUser(t, "buyer", first.Id)
				require.NoError(t, DB.Create(&PromoterProfile{UserId: first.Id, ManualTier: x}).Error)
				require.NoError(t, DB.Create(&PromoterProfile{UserId: second.Id, ManualTier: y}).Error)
				require.NoError(t, DB.Create(&PromoterProfile{UserId: leader.Id, ManualTier: 5}).Error)
				dept := Department{LeaderUserId: leader.Id}
				require.NoError(t, DB.Create(&dept).Error)
				for _, u := range []int{first.Id, second.Id} {
					require.NoError(t, DB.Create(&DepartmentMember{UserId: u, DepartmentId: dept.Id}).Error)
				}
				completedAt := time.Now().Unix()
				run := func(trade string) error {
					return DB.Transaction(func(tx *gorm.DB) error {
						return enqueueTierBasedCommission(tx, trade, buyer.Id, completedAt, 100000, decimal.NewFromInt(100))
					})
				}
				require.NoError(t, run("matrix"))
				require.NoError(t, run("matrix"))
				var rows []InviteCommissionLedger
				require.NoError(t, DB.Where("topup_trade_no = ?", "matrix").Find(&rows).Error)
				s := common.GetInviteTierSettings()
				expected := map[int]int64{1: decimal.NewFromInt(100000).Mul(decimal.NewFromFloat(s.FirstLevelRates[x])).IntPart()}
				if x == 3 || x == 5 {
					expected[3] = 1000
				}
				if x == 4 {
					expected[4] = 3500
				}
				if x < 4 {
					expected[2] = decimal.NewFromInt(100000).Mul(decimal.NewFromFloat(s.SecondLevelMatrix[y][x])).IntPart()
					if y == 4 {
						expected[5] = decimal.NewFromInt(100000).Mul(decimal.NewFromFloat(s.LeaderSlotRates[x])).IntPart()
					}
				}
				require.Len(t, rows, len(expected))
				for _, row := range rows {
					require.Equal(t, int64(expected[row.CommissionLevel]), row.CommissionQuota)
					if row.CommissionLevel == 1 || row.CommissionLevel == 3 {
						require.Equal(t, buyer.Id, row.DirectInviteeUserId)
					}
				}
				var usage SecondLevelMonthlyUsage
				if x < 4 {
					require.NoError(t, DB.First(&usage).Error)
					require.Equal(t, int64(10000), usage.UsedBaseCents)
				}
			})
		}
	}
}
func TestInviteTierMonthlyBaseAndBonusGuard(t *testing.T) {
	setupTierTest(t)
	second := createInviteCommissionTestUser(t, "second_cap", 0)
	first := createInviteCommissionTestUser(t, "first_cap", second.Id)
	buyer := createInviteCommissionTestUser(t, "buyer_cap", first.Id)
	require.NoError(t, DB.Create(&PromoterProfile{UserId: first.Id, ManualTier: 3}).Error)
	completedAt := time.Now().Unix()
	for i := 0; i < 3; i++ {
		require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
			return enqueueTierBasedCommission(tx, fmt.Sprintf("cap%d", i), buyer.Id, completedAt, 150000, decimal.NewFromInt(150))
		}))
	}
	var rows []InviteCommissionLedger
	require.NoError(t, DB.Where("commission_level = 2").Order("id").Find(&rows).Error)
	require.Len(t, rows, 2)
	require.Equal(t, int64(int64(4500)), rows[0].CommissionQuota)
	require.Equal(t, int64(int64(1500)), rows[1].CommissionQuota)
	var count int64
	require.NoError(t, DB.Model(&InviteCommissionLedger{}).Where("commission_level = 3").Count(&count).Error)
	require.Equal(t, int64(1), count)
}
func TestInviteTierMatrixInvalidIndices(t *testing.T) {
	for _, pair := range [][2]int{{-1, 0}, {6, 0}, {0, -1}, {0, 6}} {
		_, err := getSecondLevelCommissionRate(pair[0], pair[1])
		require.Error(t, err)
	}
}
func TestInviteTierOldIndexMigration(t *testing.T) {
	setupTierTest(t)
	require.NoError(t, DB.Exec("CREATE UNIQUE INDEX idx_invite_commission_trade_inviter ON invite_commission_ledgers (topup_trade_no, inviter_user_id)").Error)
	require.NoError(t, migrateInviteCommissionUniqueIndex(DB))
	require.False(t, DB.Migrator().HasIndex(&InviteCommissionLedger{}, "idx_invite_commission_trade_inviter"))
	require.True(t, DB.Migrator().HasIndex(&InviteCommissionLedger{}, "idx_invite_commission_trade_inviter_level"))
	require.NoError(t, migrateInviteCommissionUniqueIndex(DB))
}

func TestInviteTierReversalReleasesBaseOnce(t *testing.T) {
	setupTierTest(t)
	second := createInviteCommissionTestUser(t, "second_reverse", 0)
	first := createInviteCommissionTestUser(t, "first_reverse", second.Id)
	buyer := createInviteCommissionTestUser(t, "buyer_reverse", first.Id)
	require.NoError(t, DB.Create(&PromoterProfile{UserId: first.Id, ManualTier: 3}).Error)
	completedAt := time.Now().Unix()
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return enqueueTierBasedCommission(tx, "reverse", buyer.Id, completedAt, 200000, decimal.NewFromInt(200))
	}))
	for i := 0; i < 2; i++ {
		require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { _, err := reverseInviteCommissionsByTradeNoTx(tx, "reverse"); return err }))
	}
	var usage SecondLevelMonthlyUsage
	require.NoError(t, DB.First(&usage).Error)
	require.Zero(t, usage.UsedBaseCents)
	var guards int64
	require.NoError(t, DB.Model(&QualifiedBonusOnceGuard{}).Count(&guards).Error)
	require.Zero(t, guards)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return enqueueTierBasedCommission(tx, "after_reverse", buyer.Id, completedAt, 200000, decimal.NewFromInt(200))
	}))
	require.NoError(t, DB.First(&usage).Error)
	require.Equal(t, int64(20000), usage.UsedBaseCents)
}

func TestInviteTierOverrideExpiryAndDatabaseFailure(t *testing.T) {
	setupTierTest(t)
	user := createInviteCommissionTestUser(t, "expiry", 0)
	require.NoError(t, DB.Create(&PromoterProfile{UserId: user.Id, AdminOverrideTier: 5, AdminOverrideExpiresAt: time.Now().Unix() - 1}).Error)
	tier, err := getTierForCommission(DB, user.Id, "2026-11")
	require.NoError(t, err)
	require.Zero(t, tier)
	require.NoError(t, DB.Migrator().DropTable(&InviteeQualification{}))
	_, err = getTierForCommission(DB, user.Id, "2026-11")
	require.Error(t, err)
}

func TestInviteTierCurrencyAndOverflow(t *testing.T) {
	setupTierTest(t)
	q, err := calculateTopUpBaseQuota(&TopUp{Status: common.TopUpStatusSuccess, PaidCurrency: "CNY", PaidMoney: 50})
	require.NoError(t, err)
	require.Equal(t, int64(50000), q)
	_, err = calculateTopUpBaseQuota(&TopUp{Status: common.TopUpStatusSuccess, PaidCurrency: "USD", PaidMoney: 50})
	require.Error(t, err)
	_, err = currentInviteCommissionPricing().inviteBaseQuota(1e30)
	require.Error(t, err)
}

func TestInviteTierStripeSettlementAndExactDecimalBasis(t *testing.T) {
	setupTierTest(t)
	setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
	for _, tc := range []struct {
		paid               float64
		wantCNY, wantQuota int64
	}{
		{3, 20, 50_000_000},
		{150, 1000, 2_500_000_000},
	} {
		order := &TopUp{Amount: 100, TradeNo: "exact_stripe_basis", Status: common.TopUpStatusSuccess,
			PaidMoney: tc.paid, PaidCurrency: "USD", PaymentProvider: PaymentProviderStripe}
		basis, ok, err := order.inviteCommissionAmounts(currentInviteCommissionPricing())
		require.NoError(t, err)
		require.True(t, ok)
		require.Equal(t, tc.wantQuota, basis.baseQuota)
		require.Equal(t, decimal.NewFromInt(tc.wantCNY).String(), basis.paidCNY().String())
		quota, err := calculateTopUpBaseQuota(order)
		require.NoError(t, err)
		require.Equal(t, tc.wantQuota, quota)
	}

	overflow := &TopUp{Amount: 100, TradeNo: "exact_stripe_overflow", Status: common.TopUpStatusSuccess,
		PaidMoney: 1e20, PaidCurrency: "USD", PaymentProvider: PaymentProviderStripe}
	_, ok, err := overflow.inviteCommissionAmounts(currentInviteCommissionPricing())
	require.Error(t, err)
	require.False(t, ok)
}

func TestInviteTierStripeTopUpAllocationAndQualification(t *testing.T) {
	setupTierTest(t)
	setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
	for _, tc := range []struct {
		trade, displayCurrency string
		presentment            float64
	}{
		{"tier_pure_usd", "", 0},
		{"tier_usd_cny", "CNY", 20.8},
	} {
		owner := createInviteCommissionTestUser(t, tc.trade+"_owner", 0)
		buyer := createInviteCommissionTestUser(t, tc.trade+"_buyer", owner.Id)
		order := &TopUp{UserId: buyer.Id, Amount: 100, Money: 120, PaidMoney: 3, PaidCurrency: "USD",
			PresentmentCurrency: tc.displayCurrency, PresentmentMoney: tc.presentment, PaymentProvider: PaymentProviderStripe,
			TradeNo: tc.trade, CreateTime: common.GetTimestamp(), CompleteTime: common.GetTimestamp(), Status: common.TopUpStatusSuccess}
		require.NoError(t, DB.Create(order).Error)
		require.NoError(t, EnqueueInviteCommissionFromTopUp(order))

		var allocation InviteCommissionAllocation
		require.NoError(t, DB.First(&allocation, "trade_no = ?", tc.trade).Error)
		require.Equal(t, int64(2000), allocation.PaidCents)
		var ledger InviteCommissionLedger
		require.NoError(t, DB.First(&ledger, "topup_trade_no = ? AND commission_level = ?", tc.trade, InviteCommissionLevelDirect).Error)
		require.Equal(t, int64(50_000_000), ledger.BaseQuota)
		require.Equal(t, int64(2000), ledger.PaidCents)
		var qualification InviteeQualification
		require.NoError(t, DB.First(&qualification, "invitee_id = ? AND status = ?", buyer.Id, 1).Error)
	}
}

func TestInviteTierStripeQualifiesAtOneYuanAcrossPayments(t *testing.T) {
	setupTierTest(t)
	setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
	owner := createInviteCommissionTestUser(t, "third_owner", 0)
	buyer := createInviteCommissionTestUser(t, "third_buyer", owner.Id)
	for n := 1; n <= 3; n++ {
		// 0.05 * 0.2 / 0.03 = 1/3 yuan. Rounding each payment before adding misses the threshold.
		order := TopUp{UserId: buyer.Id, Amount: 1, PaidMoney: 0.05, PaidCurrency: "USD",
			TradeNo: fmt.Sprintf("third_%d", n), PaymentProvider: PaymentProviderStripe, Status: common.TopUpStatusSuccess}
		if n == 1 {
			order.PresentmentMoney, order.PresentmentCurrency = 1.04, "CNY"
		}
		require.NoError(t, DB.Create(&order).Error)
		require.NoError(t, EnqueueInviteCommissionFromTopUp(&order))
		qualified, err := checkInviteeQualified(DB, buyer.Id)
		require.NoError(t, err)
		require.Equal(t, n == 3, qualified)
	}
}

func TestInviteTierQualificationSkipsBadStripePricingAndIgnoresNonStripeQuotaPricing(t *testing.T) {
	for _, tc := range []struct {
		name                          string
		price, stripeUnitPrice, quota float64
		includeStripe                 bool
	}{
		{name: "stripe_price_invalid", price: 0, stripeUnitPrice: 0.03, quota: 500_000, includeStripe: true},
		{name: "stripe_unit_price_invalid", price: 0.2, stripeUnitPrice: 0, quota: 500_000, includeStripe: true},
		{name: "non_stripe_price_invalid", price: 0, stripeUnitPrice: 0.03, quota: 500_000},
		{name: "non_stripe_quota_invalid", price: 0.2, stripeUnitPrice: 0.03, quota: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			setupTierTest(t)
			settings := common.GetInviteTierSettings()
			settings.ActivatedAt = 0
			require.NoError(t, common.SetInviteTierSettings(settings))
			setInviteCommissionTestPrices(t, tc.price, tc.stripeUnitPrice, tc.quota)
			inviter := createInviteCommissionTestUser(t, "qualification_owner_"+tc.name, 0)
			buyer := createInviteCommissionTestUser(t, "qualification_buyer_"+tc.name, inviter.Id)
			if tc.includeStripe {
				stripeOrder := TopUp{UserId: buyer.Id, Amount: 100, Money: 100, PaidMoney: 0.2,
					PaidCurrency: "USD", PaymentMethod: PaymentMethodStripe, PaymentProvider: PaymentProviderStripe,
					TradeNo: "qualification_stripe_" + tc.name, Status: common.TopUpStatusSuccess}
				require.NoError(t, DB.Create(&stripeOrder).Error)
				_, _, ok, err := stripeOrder.inviteCommissionPaidCNY(currentInviteCommissionPricing())
				require.ErrorIs(t, err, errStripeCommissionPricing)
				require.False(t, ok)
			}
			epayOrder := TopUp{UserId: buyer.Id, Amount: 100, Money: 1, PaidMoney: 1,
				PaidCurrency: "CNY", PaymentMethod: "epay", PaymentProvider: PaymentProviderEpay,
				TradeNo: "qualification_epay_" + tc.name, Status: common.TopUpStatusSuccess}
			require.NoError(t, DB.Create(&epayOrder).Error)

			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
				return tryMarkInviteeQualified(tx, buyer.Id, epayOrder.TradeNo)
			}))
			qualified, err := checkInviteeQualified(DB, buyer.Id)
			require.NoError(t, err)
			require.True(t, qualified, "the EPay CNY payment must qualify despite Stripe or quota pricing errors")

			batchBuyer := createInviteCommissionTestUser(t, "qualification_batch_buyer_"+tc.name, inviter.Id)
			require.NoError(t, DB.Model(batchBuyer).Updates(map[string]any{
				"created_at": common.GetTimestamp() - 8*86400,
				"used_quota": 1,
			}).Error)
			batchOrder := TopUp{UserId: batchBuyer.Id, Amount: 100, Money: 1, PaidMoney: 1,
				PaidCurrency: "CNY", PaymentMethod: "epay", PaymentProvider: PaymentProviderEpay,
				TradeNo: "qualification_batch_epay_" + tc.name, Status: common.TopUpStatusSuccess}
			require.NoError(t, DB.Create(&batchOrder).Error)
			require.NoError(t, RefreshInviteQualifications(common.GetTimestamp()))
			qualified, err = checkInviteeQualified(DB, batchBuyer.Id)
			require.NoError(t, err)
			require.True(t, qualified, "batch refresh must continue across non-Stripe pricing errors")
		})
	}
}

func TestInviteTierStripeSubscriptionMirrorUSDExcludedFromCommissionAndQualification(t *testing.T) {
	setupTierTest(t)
	settings := common.GetInviteTierSettings()
	settings.ActivatedAt = 0
	require.NoError(t, common.SetInviteTierSettings(settings))
	setInviteCommissionTestPrices(t, 0.2, 0.03, 500_000)
	inviter := createInviteCommissionTestUser(t, "qualification_sub_owner", 0)
	buyer := createInviteCommissionTestUser(t, "qualification_sub_buyer", inviter.Id)
	order := TopUp{UserId: buyer.Id, Amount: 0, Money: 1, PaidMoney: 0.2, PaidCurrency: "USD",
		PaymentMethod: PaymentMethodStripe, PaymentProvider: PaymentProviderStripe, TradeNo: "sub_qualification_usd",
		Status: common.TopUpStatusSuccess}
	require.NoError(t, DB.Create(&order).Error)

	require.NoError(t, EnqueueInviteCommissionFromTopUp(&order))
	var ledgerCount int64
	require.NoError(t, DB.Model(&InviteCommissionLedger{}).Where("topup_trade_no = ?", order.TradeNo).Count(&ledgerCount).Error)
	require.Zero(t, ledgerCount)
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error {
		return tryMarkInviteeQualified(tx, buyer.Id, order.TradeNo)
	}))
	qualified, err := checkInviteeQualified(DB, buyer.Id)
	require.NoError(t, err)
	require.False(t, qualified)
}

func TestInviteTierCrossDatabase(t *testing.T) {
	for _, dialect := range []string{"mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupTierTest(t)
			db := capabilitySyncTestDB(t, dialect)
			common.UsingSQLite = false
			common.UsingMySQL = dialect == "mysql"
			common.UsingPostgreSQL = dialect == "postgres"
			initCol()
			require.NoError(t, db.AutoMigrate(&User{}, &InviteCommissionLedger{}, &PromoterProfile{}, &InviteeQualification{}, &InviteCommissionAllocation{}, &QualifiedBonusOnceGuard{}, &SecondLevelMonthlyUsage{}, &Department{}, &DepartmentMember{}, &PromoterIdentity{}, &InviteRiskSignal{}, &InviteSubject{}, &PaymentRiskCase{}, &InviteCommissionStatement{}, &InviteCommissionDebt{}, &InvitePoolMonth{}, &InvitePoolCarry{}, &PromoterApplication{}, &InviteEarlyPayout{}, &InviteRebind{}, &InviteAdminAction{}))
			require.NoError(t, db.Exec("CREATE UNIQUE INDEX idx_invite_commission_trade_inviter ON invite_commission_ledgers (topup_trade_no, inviter_user_id)").Error)
			require.NoError(t, migrateInviteCommissionUniqueIndex(db))
			require.NoError(t, migrateInviteCommissionUniqueIndex(db))
			second := createInviteCommissionTestUser(t, "cross_second", 0)
			first := createInviteCommissionTestUser(t, "cross_first", second.Id)
			buyer := createInviteCommissionTestUser(t, "cross_buyer", first.Id)
			require.NoError(t, db.Create(&PromoterProfile{UserId: first.Id, ManualTier: 3}).Error)
			completedAt := time.Now().Unix()
			errors := make(chan error, 8)
			for i := 0; i < 8; i++ {
				go func() {
					errors <- db.Transaction(func(tx *gorm.DB) error {
						return enqueueTierBasedCommission(tx, "concurrent", buyer.Id, completedAt, 5000000000, decimal.NewFromInt(100))
					})
				}()
			}
			for i := 0; i < 8; i++ {
				require.NoError(t, <-errors)
			}
			var usage SecondLevelMonthlyUsage
			require.NoError(t, db.First(&usage).Error)
			require.Equal(t, int64(10000), usage.UsedBaseCents)
			var rows []InviteCommissionLedger
			require.NoError(t, db.Find(&rows).Error)
			require.Len(t, rows, 3)
			for _, row := range rows {
				require.Equal(t, int64(5000000000), row.BaseQuota)
			}
			// Different payment sources must contend on the same remaining base.
			for i := 0; i < 8; i++ {
				go func(i int) {
					errors <- db.Transaction(func(tx *gorm.DB) error {
						return enqueueTierBasedCommission(tx, fmt.Sprintf("different_%d", i), buyer.Id, completedAt, 100000, decimal.NewFromInt(100))
					})
				}(i)
			}
			for i := 0; i < 8; i++ {
				require.NoError(t, <-errors)
			}
			require.NoError(t, db.First(&usage).Error)
			require.Equal(t, int64(20000), usage.UsedBaseCents)

			require.NoError(t, db.AutoMigrate(&TopUp{}, &InviteCommissionDailyCapState{}))
			owner := createInviteCommissionTestUser(t, "cross_settle_owner", 0)
			_, order := tierPayment(t, owner, "cross_settle_buyer")
			paymentRows := tierRows(t, order.TradeNo)
			now := paymentRows[0].NextRetryAt + 1
			require.NoError(t, IssueInviteStatements(now))
			for i := 0; i < 8; i++ {
				go func() { _, _, e := settleTierCommission(paymentRows[0].Id, 0, now); errors <- e }()
			}
			for i := 0; i < 8; i++ {
				require.NoError(t, <-errors)
			}
			var paid User
			require.NoError(t, db.First(&paid, owner.Id).Error)
			require.Equal(t, paymentRows[0].CommissionQuota, paid.AffQuota)
			for i := 0; i < 8; i++ {
				go func(i int) {
					if i%2 == 0 {
						_, _, e := settleTierCommission(paymentRows[1].Id, 0, now)
						errors <- e
						return
					}
					errors <- db.Transaction(func(tx *gorm.DB) error {
						var source TopUp
						if e := inviteLock(tx).First(&source, order.Id).Error; e != nil {
							return e
						}
						if e := tx.Model(&source).Update("status", "refunded").Error; e != nil {
							return e
						}
						_, e := reverseInviteCommissionsByTradeNoTx(tx, order.TradeNo)
						return e
					})
				}(i)
			}
			for i := 0; i < 8; i++ {
				require.NoError(t, <-errors)
			}
			require.NoError(t, db.First(&paid, owner.Id).Error)
			require.Zero(t, paid.AffQuota)
			var count int64
			require.NoError(t, db.Model(&InviteCommissionLedger{}).Where("source_trade_no = ? AND status <> ?", order.TradeNo, InviteCommissionStatusSkipped).Count(&count).Error)
			require.Zero(t, count)

		})
	}
}

func TestInviteTierOptionPatchPersistsFullSnapshot(t *testing.T) {
	setupTierTest(t)
	s := common.GetInviteTierSettings()
	s.Enabled = false
	require.NoError(t, common.SetInviteTierSettings(s))
	common.OptionMapRWMutex.Lock()
	old := common.OptionMap
	common.OptionMap = map[string]string{}
	common.OptionMapRWMutex.Unlock()
	t.Cleanup(func() { common.OptionMapRWMutex.Lock(); common.OptionMap = old; common.OptionMapRWMutex.Unlock() })
	require.NoError(t, UpdateOption("InviteTierSettings", `{"second_level_monthly_cap_money":300}`))
	require.NoError(t, UpdateOption("InviteTierSettings", `{"qualified_threshold_money":60}`))
	var stored Option
	require.NoError(t, DB.First(&stored, "key = ?", "InviteTierSettings").Error)
	require.NoError(t, common.SetInviteTierSettings(s))
	require.NoError(t, common.UpdateInviteTierSettingsByJSONString(stored.Value))
	require.Equal(t, 300.0, common.GetInviteTierSettings().SecondLevelMonthlyCapMoney)
	require.Equal(t, 60.0, common.GetInviteTierSettings().QualifiedThresholdMoney)
	require.Error(t, UpdateOption("InviteTierSettings", `{"enabled":true}`))
	var after Option
	require.NoError(t, DB.First(&after, "key = ?", "InviteTierSettings").Error)
	require.Equal(t, stored.Value, after.Value)
}

func TestInviteTierCentsOverflow(t *testing.T) {
	setupTierTest(t)
	require.ErrorIs(t, enqueueTierBasedCommission(DB, "overflow-cents", 1, common.GetTimestamp(), 1, decimal.NewFromInt(1<<63-1)), ErrInviteInvalid)
}

func TestInviteTierEnableRequiresPersistentSecret(t *testing.T) {
	setupTierTest(t)
	t.Setenv("CRYPTO_SECRET", "")
	t.Setenv("SESSION_SECRET", "")
	require.ErrorContains(t, UpdateOption("InviteTierSettings", `{"enabled":true,"activated_at":1}`), "invite.crypto_required")
}
