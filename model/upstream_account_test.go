package model

import (
	"database/sql"
	"errors"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
)

func setupUpstreamAccountTestDB(t *testing.T) *gorm.DB {
	t.Helper()

	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	originDB := DB
	originLogDB := LOG_DB
	originSQLite := common.UsingSQLite
	originMySQL := common.UsingMySQL
	originPostgres := common.UsingPostgreSQL
	DB = db
	LOG_DB = db
	common.UsingSQLite = true
	common.UsingMySQL = false
	common.UsingPostgreSQL = false
	initCol()

	t.Cleanup(func() {
		DB = originDB
		LOG_DB = originLogDB
		common.UsingSQLite = originSQLite
		common.UsingMySQL = originMySQL
		common.UsingPostgreSQL = originPostgres
		initCol()
	})

	if err := db.AutoMigrate(&UpstreamAccount{}, &UpstreamAccountSnapshot{}, &Option{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.AutoMigrate(cashAccountingModels()...); err != nil {
		t.Fatal(err)
	}
	return db
}

func allowUpstreamAccountTestPrivateFetch(t *testing.T) {
	t.Helper()
	fetchSetting := system_setting.GetFetchSetting()
	origin := *fetchSetting
	fetchSetting.EnableSSRFProtection = false
	t.Cleanup(func() {
		*fetchSetting = origin
	})
}

func seedUpstreamAccountSnapshot(
	t *testing.T,
	signature string,
	config UpstreamAccountRemoteConfig,
	syncedAt int64,
	walletQuota int64,
	walletUsedQuota int64,
	subscriptions []UpstreamAccountSubscriptionSnapshot,
) {
	t.Helper()
	payload, err := common.Marshal(subscriptions)
	if err != nil {
		t.Fatalf("marshal subscriptions: %v", err)
	}
	snapshot := UpstreamAccountSnapshot{
		SelectionSignature: signature,
		ComboId:            upstreamAccountSnapshotComboID,
		ConfigHash:         upstreamAccountRemoteObserverConfigHash(config),
		Status:             upstreamAccountRemoteSnapshotStatusSuccess,
		RemoteQuotaPerUnit: common.QuotaPerUnit,
		WalletQuota:        walletQuota,
		WalletUsedQuota:    walletUsedQuota,
		SubscriptionStates: string(payload),
		SyncedAt:           syncedAt,
		CreatedAt:          syncedAt,
	}
	if err := DB.Create(&snapshot).Error; err != nil {
		t.Fatalf("seed snapshot: %v", err)
	}
}

func TestUpstreamAccountKeepsLegacyStorageCompatibility(t *testing.T) {
	if got := (UpstreamAccount{}).TableName(); got != "profit_board_upstream_accounts" {
		t.Fatalf("unexpected account table: %s", got)
	}
	if got := (UpstreamAccountSnapshot{}).TableName(); got != "profit_board_remote_snapshots" {
		t.Fatalf("unexpected snapshot table: %s", got)
	}
	if got := upstreamAccountSnapshotSignature(42); got != "profit_board_account:42" {
		t.Fatalf("unexpected snapshot signature: %s", got)
	}
}

func TestNormalizeAndValidateUpstreamAccountTypes(t *testing.T) {
	allowUpstreamAccountTestPrivateFetch(t)

	newAPI := normalizeUpstreamAccount(UpstreamAccount{
		Name:                "  primary  ",
		AccountType:         " NEWAPI ",
		BaseURL:             " https://api.example.com/// ",
		UserID:              7,
		AccessToken:         " token ",
		ResourceDisplayMode: "invalid",
	})
	if newAPI.Name != "primary" || newAPI.AccountType != UpstreamAccountTypeNewAPI || newAPI.BaseURL != "https://api.example.com" {
		t.Fatalf("unexpected new-api normalization: %+v", newAPI)
	}
	if newAPI.ResourceDisplayMode != UpstreamAccountResourceDisplayBoth {
		t.Fatalf("unexpected display mode: %s", newAPI.ResourceDisplayMode)
	}
	if err := validateUpstreamAccount(newAPI, true); err != nil {
		t.Fatalf("validate new-api account: %v", err)
	}

	sub2api := normalizeUpstreamAccount(UpstreamAccount{
		Name:                "sub2api",
		AccountType:         " SUB2API ",
		BaseURL:             "https://sub.example.com/",
		UserID:              99,
		Email:               " user@example.com ",
		Password:            " password ",
		ResourceDisplayMode: UpstreamAccountResourceDisplaySubscription,
	})
	if sub2api.UserID != 0 || sub2api.ResourceDisplayMode != UpstreamAccountResourceDisplayWallet {
		t.Fatalf("unexpected sub2api normalization: %+v", sub2api)
	}
	if err := validateUpstreamAccount(sub2api, true); err != nil {
		t.Fatalf("validate sub2api account: %v", err)
	}

	if err := validateUpstreamAccount(UpstreamAccount{}, true); !errors.Is(err, ErrUpstreamAccountNameEmpty) {
		t.Fatalf("expected empty-name error, got %v", err)
	}
	if err := validateUpstreamAccount(UpstreamAccount{Name: "unsupported", AccountType: "other"}, true); !errors.Is(err, ErrUpstreamAccountTypeUnsupported) {
		t.Fatalf("expected unsupported-type error, got %v", err)
	}
}

func TestSaveUpstreamAccountEncryptsAndPreservesSecret(t *testing.T) {
	db := setupUpstreamAccountTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)

	saved, err := SaveUpstreamAccount(UpstreamAccount{
		Name:                "primary",
		AccountType:         UpstreamAccountTypeNewAPI,
		BaseURL:             "https://api.example.com/",
		UserID:              7,
		AccessToken:         "token-secret-value",
		Enabled:             true,
		ResourceDisplayMode: UpstreamAccountResourceDisplayBoth,
	})
	if err != nil {
		t.Fatalf("save account: %v", err)
	}
	if saved.AccessTokenMasked != "toke****alue" {
		t.Fatalf("unexpected token mask: %s", saved.AccessTokenMasked)
	}

	stored := UpstreamAccount{}
	if err := db.First(&stored, saved.Id).Error; err != nil {
		t.Fatalf("load account: %v", err)
	}
	if stored.AccessTokenEncrypted == "" || stored.AccessTokenEncrypted == "token-secret-value" {
		t.Fatalf("token was not encrypted: %q", stored.AccessTokenEncrypted)
	}
	plain, err := decryptUpstreamAccountRemoteSecret(stored.AccessTokenEncrypted)
	if err != nil || plain != "token-secret-value" {
		t.Fatalf("decrypt token: value=%q err=%v", plain, err)
	}

	updated, err := SaveUpstreamAccount(UpstreamAccount{
		Id:                  saved.Id,
		Name:                "primary-updated",
		AccountType:         UpstreamAccountTypeNewAPI,
		BaseURL:             "https://api.example.com",
		UserID:              7,
		Enabled:             true,
		ResourceDisplayMode: UpstreamAccountResourceDisplayWallet,
	})
	if err != nil {
		t.Fatalf("update account without token: %v", err)
	}
	if updated.AccessTokenMasked != saved.AccessTokenMasked {
		t.Fatalf("token was not preserved: before=%s after=%s", saved.AccessTokenMasked, updated.AccessTokenMasked)
	}
}

func upstreamAccountFloat64(value float64) *float64 {
	return &value
}

func TestUpstreamAccountGroupAndBalanceAlertPersistence(t *testing.T) {
	setupUpstreamAccountTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)

	created, err := SaveUpstreamAccount(UpstreamAccount{
		Name:                     "grouped-account",
		AccountType:              UpstreamAccountTypeNewAPI,
		BaseURL:                  "https://api.example.com",
		UserID:                   7,
		AccessToken:              "account-token",
		Enabled:                  true,
		GroupName:                "  Production  ",
		BalanceAlertThresholdUSD: upstreamAccountFloat64(12.12345678),
	})
	if err != nil {
		t.Fatalf("create account: %v", err)
	}
	if created.GroupName != "Production" || created.BalanceAlertThresholdUSD == nil || *created.BalanceAlertThresholdUSD != 12.123457 {
		t.Fatalf("unexpected normalized fields: %+v", created)
	}

	// A legacy update that does not carry either new JSON field must preserve both.
	updated, err := SaveUpstreamAccount(UpstreamAccount{
		Id:          created.Id,
		Name:        "grouped-account-updated",
		AccountType: UpstreamAccountTypeNewAPI,
		BaseURL:     "https://api.example.com",
		UserID:      7,
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("legacy update: %v", err)
	}
	if updated.GroupName != "Production" || updated.BalanceAlertThresholdUSD == nil || *updated.BalanceAlertThresholdUSD != 12.123457 {
		t.Fatalf("legacy update did not preserve settings: %+v", updated)
	}

	// Explicit metadata updates replace the previous values.
	updated, err = SaveUpstreamAccount(UpstreamAccount{
		Id:                               created.Id,
		Name:                             "grouped-account-reassigned",
		AccountType:                      UpstreamAccountTypeNewAPI,
		BaseURL:                          "https://api.example.com",
		UserID:                           7,
		Enabled:                          true,
		GroupName:                        "  Staging  ",
		BalanceAlertThresholdUSD:         upstreamAccountFloat64(7.7654321),
		GroupNameProvided:                true,
		BalanceAlertThresholdUSDProvided: true,
	})
	if err != nil {
		t.Fatalf("update account metadata: %v", err)
	}
	if updated.GroupName != "Staging" || updated.BalanceAlertThresholdUSD == nil || *updated.BalanceAlertThresholdUSD != 7.765432 {
		t.Fatalf("explicit metadata update was not applied: %+v", updated)
	}

	// Explicit empty group and explicit nil threshold clear the values.
	updated, err = SaveUpstreamAccount(UpstreamAccount{
		Id:                               created.Id,
		Name:                             "grouped-account-cleared",
		AccountType:                      UpstreamAccountTypeNewAPI,
		BaseURL:                          "https://api.example.com",
		UserID:                           7,
		Enabled:                          true,
		GroupNameProvided:                true,
		BalanceAlertThresholdUSDProvided: true,
	})
	if err != nil {
		t.Fatalf("clear account settings: %v", err)
	}
	if updated.GroupName != "" || updated.BalanceAlertThresholdUSD != nil {
		t.Fatalf("fields did not clear: %+v", updated)
	}
	var stored sql.NullFloat64
	if err := DB.Raw("SELECT balance_alert_threshold_usd FROM profit_board_upstream_accounts WHERE id = ?", created.Id).Scan(&stored).Error; err != nil {
		t.Fatalf("read nullable threshold: %v", err)
	}
	if stored.Valid {
		t.Fatalf("cleared threshold was not stored as SQL NULL: %+v", stored)
	}

	// Option projections must own their threshold pointer.
	account, err := getUpstreamAccountByID(created.Id)
	if err != nil {
		t.Fatalf("reload account: %v", err)
	}
	account.BalanceAlertThresholdUSD = upstreamAccountFloat64(8)
	projection := buildUpstreamAccountOption(*account, UpstreamAccountState{})
	*projection.BalanceAlertThresholdUSD = 9
	if *account.BalanceAlertThresholdUSD != 8 {
		t.Fatal("projected threshold pointer is shared with the model")
	}
}

func TestUpstreamAccountAlertThresholdValidationAndZero(t *testing.T) {
	setupUpstreamAccountTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)
	for _, invalid := range []float64{-1, -0.0000001, math.NaN(), math.Inf(1), math.Inf(-1), 1_000_000_000.000001, math.Nextafter(1_000_000_000, math.Inf(1))} {
		_, err := SaveUpstreamAccount(UpstreamAccount{
			Name:                     "invalid-threshold",
			AccountType:              UpstreamAccountTypeOpenRouter,
			BalanceAlertThresholdUSD: upstreamAccountFloat64(invalid),
		})
		if !errors.Is(err, ErrUpstreamAccountAlertThresholdInvalid) {
			t.Fatalf("threshold %v error = %v", invalid, err)
		}
	}
	if err := validateUpstreamAccount(UpstreamAccount{Name: "long-group", GroupName: strings.Repeat("界", 65), AccountType: UpstreamAccountTypeOpenRouter}, true); !errors.Is(err, ErrUpstreamAccountGroupTooLong) {
		t.Fatalf("expected rune-count group length error, got %v", err)
	}

	zero, err := SaveUpstreamAccount(UpstreamAccount{
		Name:                     "zero-threshold",
		AccountType:              UpstreamAccountTypeOpenRouter,
		AccessToken:              "zero-threshold-token",
		BalanceAlertThresholdUSD: upstreamAccountFloat64(math.Copysign(0, -1)),
	})
	if err != nil {
		t.Fatalf("save zero threshold: %v", err)
	}
	if zero.BalanceAlertThresholdUSD == nil || math.Signbit(*zero.BalanceAlertThresholdUSD) || *zero.BalanceAlertThresholdUSD != 0 {
		t.Fatalf("negative zero was not normalized: %+v", zero)
	}
}

func TestOpenRouterAccountLegacyUpdatePreservesAlertMetadata(t *testing.T) {
	setupUpstreamAccountTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)
	created, err := SaveUpstreamAccount(UpstreamAccount{
		Name:                     "openrouter-alert-account",
		AccountType:              UpstreamAccountTypeOpenRouter,
		AccessToken:              "openrouter-alert-token",
		Enabled:                  true,
		GroupName:                "Operations",
		BalanceAlertThresholdUSD: upstreamAccountFloat64(28.5),
	})
	if err != nil {
		t.Fatalf("create OpenRouter account: %v", err)
	}
	updated, err := SaveUpstreamAccount(UpstreamAccount{
		Id:          created.Id,
		Name:        "openrouter-alert-account-updated",
		AccountType: UpstreamAccountTypeOpenRouter,
		Enabled:     false,
	})
	if err != nil {
		t.Fatalf("legacy OpenRouter update: %v", err)
	}
	if updated.GroupName != "Operations" || updated.BalanceAlertThresholdUSD == nil || *updated.BalanceAlertThresholdUSD != 28.5 {
		t.Fatalf("legacy OpenRouter edit erased alert metadata: %+v", updated)
	}
}

func TestUpstreamAccountSQLiteMigrationAddsAlertColumns(t *testing.T) {
	db := setupUpstreamAccountTestDB(t)
	if err := db.Migrator().DropTable(&UpstreamAccount{}); err != nil {
		t.Fatalf("drop current schema: %v", err)
	}
	if err := db.Exec("CREATE TABLE profit_board_upstream_accounts (id integer primary key, name varchar(128) not null, resource_display_mode varchar(24), email varchar(255), password_encrypted text)").Error; err != nil {
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := ensureUpstreamAccountColumnsSQLite(); err != nil {
		t.Fatalf("add legacy columns: %v", err)
	}
	for _, column := range []string{"group_name", "balance_alert_threshold_usd"} {
		if !db.Migrator().HasColumn("profit_board_upstream_accounts", column) {
			t.Fatalf("missing migrated column %s", column)
		}
	}
}

func TestUpstreamAccountSettingsPersistenceAndInvalidStorage(t *testing.T) {
	db := setupUpstreamAccountTestDB(t)
	settings, err := GetUpstreamAccountSettings()
	if err != nil || settings.DefaultBalanceAlertThresholdUSD != DefaultUpstreamAccountBalanceAlertThresholdUSD {
		t.Fatalf("default settings = %+v, err=%v", settings, err)
	}
	settings, err = SaveUpstreamAccountSettings(UpstreamAccountSettings{DefaultBalanceAlertThresholdUSD: 0})
	if err != nil || settings.DefaultBalanceAlertThresholdUSD != 0 {
		t.Fatalf("save disabled threshold = %+v, err=%v", settings, err)
	}
	settings, err = SaveUpstreamAccountSettings(UpstreamAccountSettings{DefaultBalanceAlertThresholdUSD: 12.12345678})
	if err != nil || settings.DefaultBalanceAlertThresholdUSD != 12.123457 {
		t.Fatalf("save rounded threshold = %+v, err=%v", settings, err)
	}
	common.OptionMapRWMutex.RLock()
	optionValue := common.OptionMap[UpstreamAccountDefaultBalanceAlertThresholdOptionKey]
	common.OptionMapRWMutex.RUnlock()
	if optionValue != "12.123457" {
		t.Fatalf("option map was not synchronized: %q", optionValue)
	}
	settings, err = GetUpstreamAccountSettings()
	if err != nil || settings.DefaultBalanceAlertThresholdUSD != 12.123457 {
		t.Fatalf("read settings = %+v, err=%v", settings, err)
	}
	if err := db.Model(&Option{}).Where("key = ?", UpstreamAccountDefaultBalanceAlertThresholdOptionKey).Update("value", "23.5").Error; err != nil {
		t.Fatalf("simulate another process update: %v", err)
	}
	settings, err = GetUpstreamAccountSettings()
	if err != nil || settings.DefaultBalanceAlertThresholdUSD != 23.5 {
		t.Fatalf("settings read used stale memory: %+v, err=%v", settings, err)
	}

	for _, invalid := range []float64{-1, math.NaN(), math.Inf(1), 1_000_000_001} {
		if _, err := SaveUpstreamAccountSettings(UpstreamAccountSettings{DefaultBalanceAlertThresholdUSD: invalid}); !errors.Is(err, ErrUpstreamAccountAlertThresholdInvalid) {
			t.Fatalf("invalid global threshold %v error = %v", invalid, err)
		}
	}
	if err := db.Model(&Option{}).Where("key = ?", UpstreamAccountDefaultBalanceAlertThresholdOptionKey).Update("value", "not-a-number").Error; err != nil {
		t.Fatalf("corrupt stored setting: %v", err)
	}
	settings, err = GetUpstreamAccountSettings()
	if err == nil || settings.DefaultBalanceAlertThresholdUSD != DefaultUpstreamAccountBalanceAlertThresholdUSD {
		t.Fatalf("invalid stored setting did not fail closed: %+v, err=%v", settings, err)
	}
	if err := db.Migrator().DropTable(&Option{}); err != nil {
		t.Fatalf("drop options table: %v", err)
	}
	settings, err = GetUpstreamAccountSettings()
	if err == nil || settings.DefaultBalanceAlertThresholdUSD != DefaultUpstreamAccountBalanceAlertThresholdUSD {
		t.Fatalf("missing options table did not fail closed: %+v, err=%v", settings, err)
	}
}

func TestUpstreamAccountSnapshotDeltaByAccountType(t *testing.T) {
	newAPIDelta, warnings := upstreamAccountRemoteSnapshotDeltaForConfig(
		UpstreamAccountRemoteConfig{AccountType: UpstreamAccountTypeNewAPI},
		UpstreamAccountSnapshot{WalletUsedQuota: 100},
		UpstreamAccountSnapshot{WalletUsedQuota: 160},
	)
	if newAPIDelta != 60 || len(warnings) != 0 {
		t.Fatalf("unexpected new-api delta: delta=%d warnings=%v", newAPIDelta, warnings)
	}

	sub2Delta, warnings := upstreamAccountRemoteSnapshotDeltaForConfig(
		UpstreamAccountRemoteConfig{AccountType: UpstreamAccountTypeSub2API},
		UpstreamAccountSnapshot{WalletQuota: 600},
		UpstreamAccountSnapshot{WalletQuota: 520},
	)
	if sub2Delta != 80 || len(warnings) != 0 {
		t.Fatalf("unexpected sub2api delta: delta=%d warnings=%v", sub2Delta, warnings)
	}

	rollbackDelta, warnings := upstreamAccountRemoteSnapshotDeltaForConfig(
		UpstreamAccountRemoteConfig{AccountType: UpstreamAccountTypeNewAPI},
		UpstreamAccountSnapshot{WalletUsedQuota: 160},
		UpstreamAccountSnapshot{WalletUsedQuota: 120},
	)
	if rollbackDelta != 0 || len(warnings) != 1 {
		t.Fatalf("unexpected rollback handling: delta=%d warnings=%v", rollbackDelta, warnings)
	}
}

func TestGetUpstreamAccountTrendAggregatesSnapshots(t *testing.T) {
	setupUpstreamAccountTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)

	originQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 1000
	t.Cleanup(func() {
		common.QuotaPerUnit = originQuotaPerUnit
	})

	saved, err := SaveUpstreamAccount(UpstreamAccount{
		Name:                "trend-account",
		AccountType:         UpstreamAccountTypeNewAPI,
		BaseURL:             "https://api.example.com",
		UserID:              8,
		AccessToken:         "trend-token",
		Enabled:             true,
		ResourceDisplayMode: UpstreamAccountResourceDisplayBoth,
	})
	if err != nil {
		t.Fatalf("save account: %v", err)
	}
	account, err := getUpstreamAccountByID(saved.Id)
	if err != nil {
		t.Fatalf("load account: %v", err)
	}
	config := account.remoteObserverConfig()
	signature := upstreamAccountSnapshotSignature(account.Id)
	first := time.Date(2026, time.July, 27, 10, 0, 0, 0, time.Local).Unix()
	second := time.Date(2026, time.July, 28, 10, 0, 0, 0, time.Local).Unix()
	third := time.Date(2026, time.July, 29, 10, 0, 0, 0, time.Local).Unix()
	seedUpstreamAccountSnapshot(t, signature, config, first, 500, 100, nil)
	seedUpstreamAccountSnapshot(t, signature, config, second, 500, 160, nil)
	seedUpstreamAccountSnapshot(t, signature, config, third, 500, 210, []UpstreamAccountSubscriptionSnapshot{{
		SubscriptionID: 1,
		PlanID:         2,
		AmountTotal:    1000,
		AmountUsed:     250,
		EndTime:        third + 86400,
		Status:         "active",
	}})

	trend, err := GetUpstreamAccountTrend(saved.Id, first-60, third+60, "day", 0)
	if err != nil {
		t.Fatalf("get trend: %v", err)
	}
	if math.Abs(trend.Account.PeriodUsedUSD-0.11) > 0.000001 {
		t.Fatalf("unexpected period usage: %+v", trend.Account)
	}
	if !trend.Account.BaselineReady || trend.Account.SnapshotCount != 3 {
		t.Fatalf("unexpected baseline state: %+v", trend.Account)
	}
	if len(trend.Points) != 2 {
		t.Fatalf("unexpected trend points: %+v", trend.Points)
	}
	pointTotal := 0.0
	for _, point := range trend.Points {
		pointTotal += point.PeriodUsedUSD
	}
	if math.Abs(pointTotal-0.11) > 0.000001 {
		t.Fatalf("unexpected trend total: %.6f", pointTotal)
	}
	if len(trend.Subscriptions) != 1 || math.Abs(trend.Subscriptions[0].RemainingQuotaUSD-0.75) > 0.000001 {
		t.Fatalf("unexpected subscriptions: %+v", trend.Subscriptions)
	}
}

func TestDeleteUpstreamAccountRemovesOnlyItsSnapshots(t *testing.T) {
	db := setupUpstreamAccountTestDB(t)
	allowUpstreamAccountTestPrivateFetch(t)

	saved, err := SaveUpstreamAccount(UpstreamAccount{
		Name:        "delete-account",
		AccountType: UpstreamAccountTypeNewAPI,
		BaseURL:     "https://api.example.com",
		UserID:      9,
		AccessToken: "delete-token",
		Enabled:     true,
	})
	if err != nil {
		t.Fatalf("save account: %v", err)
	}
	targetSignature := upstreamAccountSnapshotSignature(saved.Id)
	for _, signature := range []string{targetSignature, "profit_board_account:other"} {
		if err := db.Create(&UpstreamAccountSnapshot{
			SelectionSignature: signature,
			ComboId:            upstreamAccountSnapshotComboID,
			ConfigHash:         "hash",
			Status:             upstreamAccountRemoteSnapshotStatusSuccess,
			SyncedAt:           common.GetTimestamp(),
		}).Error; err != nil {
			t.Fatalf("seed snapshot: %v", err)
		}
	}

	if err := DeleteUpstreamAccount(saved.Id); err != nil {
		t.Fatalf("delete account: %v", err)
	}
	if err := db.First(&UpstreamAccount{}, saved.Id).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("account still exists or query failed: %v", err)
	}
	var targetCount int64
	if err := db.Model(&UpstreamAccountSnapshot{}).Where("selection_signature = ?", targetSignature).Count(&targetCount).Error; err != nil {
		t.Fatalf("count target snapshots: %v", err)
	}
	if targetCount != 0 {
		t.Fatalf("target snapshots were not deleted: %d", targetCount)
	}
	var unrelatedCount int64
	if err := db.Model(&UpstreamAccountSnapshot{}).Where("selection_signature = ?", "profit_board_account:other").Count(&unrelatedCount).Error; err != nil {
		t.Fatalf("count unrelated snapshots: %v", err)
	}
	if unrelatedCount != 1 {
		t.Fatalf("unrelated snapshots changed: %d", unrelatedCount)
	}
}
