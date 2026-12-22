package model

import (
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInvoiceContentSchemaAcrossDialects(t *testing.T) {
	base, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := base.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	for _, dialect := range []gorm.Dialector{
		&sqlite.Dialector{Conn: conn},
		mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}),
		postgres.New(postgres.Config{Conn: conn}),
	} {
		t.Run(dialect.Name(), func(t *testing.T) {
			db, err := gorm.Open(dialect, &gorm.Config{DryRun: true, DisableAutomaticPing: true})
			require.NoError(t, err)
			stmt := &gorm.Statement{DB: db}
			require.NoError(t, stmt.Parse(&InvoiceRequest{}))
			require.Equal(t, "invoice_requests", stmt.Schema.Table)
			field := stmt.Schema.LookUpField("invoice_content")
			require.NotNil(t, field)
			require.Equal(t, "varchar(128)", dialect.DataTypeOf(field))
			require.True(t, field.NotNull)
			require.True(t, field.HasDefaultValue)
			require.Equal(t, "", field.DefaultValue)
			require.Equal(t, "", field.DefaultValueInterface)
		})
	}
}

func TestInvoiceContentOptionPersistenceAndReload(t *testing.T) {
	setupPulseOptionTestDB(t)
	previous := operation_setting.GetInvoiceContentOptionsText()
	t.Cleanup(func() { operation_setting.LoadInvoiceContentOptionsFromDB(previous) })
	const key = operation_setting.InvoiceContentOptionsKey
	checkSnapshot := func(want string) {
		t.Helper()
		require.Equal(t, want, common.OptionMap[key])
		require.Equal(t, want, operation_setting.GetInvoiceContentOptionsText())
	}
	_, err := operation_setting.UpdateInvoiceContentOptions("上次启动的临时配置")
	require.NoError(t, err)
	InitOptionMap()
	checkSnapshot(operation_setting.DefaultInvoiceContentOptionsText())
	require.Error(t, UpdateOption(key, " \r\n"))
	var count int64
	require.NoError(t, DB.Model(&Option{}).Count(&count).Error)
	require.Zero(t, count)

	const canonical = "软件测试费\n软件开发费"
	require.NoError(t, UpdateOption(key, " 软件测试费 \r\n软件开发费\r软件测试费"))
	require.Error(t, UpdateOption(key, "控制\x00字符"))
	var stored Option
	require.NoError(t, DB.First(&stored, Option{Key: key}).Error)
	require.Equal(t, canonical, stored.Value)
	checkSnapshot(canonical)

	for _, tc := range []struct{ dbValue, want string }{
		{" 甲\r乙\r\n甲", "甲\n乙"},
		{"错误\t配置", "甲\n乙"},
		{" ", operation_setting.DefaultInvoiceContentOptionsText()},
	} {
		require.NoError(t, DB.Model(&stored).Update("value", tc.dbValue).Error)
		loadOptionsFromDatabase()
		checkSnapshot(tc.want)
	}

	// Settings saves and periodic reloads may overlap on one instance.
	var workers sync.WaitGroup
	for i := range 8 {
		workers.Go(func() {
			if err := UpdateOption(key, fmt.Sprintf("并发保存 %d", i)); err != nil {
				t.Error(err)
			}
		})
		workers.Go(loadOptionsFromDatabase)
	}
	workers.Wait()
	require.NoError(t, DB.First(&stored, Option{Key: key}).Error)
	checkSnapshot(stored.Value)
}

func TestInvoiceContentOptionCanonicalKeyAndFailedWrite(t *testing.T) {
	setupPulseOptionTestDB(t)
	previous := operation_setting.GetInvoiceContentOptionsText()
	t.Cleanup(func() { operation_setting.LoadInvoiceContentOptionsFromDB(previous) })
	// Shadow the fixture table on its single SQLite connection. A NOCASE key
	// exercises a DB that can match a spelling different from the Go string.
	require.NoError(t, DB.Exec(`CREATE TEMP TABLE options (
		key TEXT PRIMARY KEY COLLATE NOCASE,
		value TEXT CHECK (value <> '写入失败')
	)`).Error)
	common.OptionMap = nil
	const key = operation_setting.InvoiceContentOptionsKey
	alias := strings.ToLower(key)
	require.ErrorIs(t, UpdateOption(alias, "别名"), errInvoiceContentOptionKey)
	require.Error(t, UpdateOption(key, "写入失败"))
	var count int64
	require.NoError(t, DB.Model(&Option{}).Count(&count).Error)
	require.Zero(t, count)
	require.Equal(t, previous, operation_setting.GetInvoiceContentOptionsText())

	require.NoError(t, DB.Create(&Option{Key: alias, Value: "手工录入"}).Error)
	require.NoError(t, UpdateOption(key, " 甲\r乙\r甲 "))
	require.Error(t, UpdateOption(key, "写入失败"))
	require.ErrorIs(t, UpdateOption(alias, "别名"), errInvoiceContentOptionKey)
	var rows []Option
	require.NoError(t, DB.Find(&rows).Error)
	require.Equal(t, []Option{{Key: key, Value: "甲\n乙"}}, rows)
	require.Equal(t, rows[0].Value, common.OptionMap[key])
	require.Equal(t, rows[0].Value, operation_setting.GetInvoiceContentOptionsText())
}

func TestCreateInvoiceRequestContentBySource(t *testing.T) {
	for _, source := range []string{InvoiceSourceTypeSystemOrder, InvoiceSourceTypeManualTransfer} {
		t.Run(source, func(t *testing.T) {
			setupInvoiceTestDB(t)
			require.NoError(t, DB.AutoMigrate(&Log{}))
			previous := operation_setting.GetInvoiceContentOptionsText()
			t.Cleanup(func() { operation_setting.LoadInvoiceContentOptionsFromDB(previous) })
			operation_setting.LoadInvoiceContentOptionsFromDB("")
			oldPrice := operation_setting.Price
			t.Cleanup(func() { operation_setting.Price = oldPrice })
			operation_setting.Price = 1
			common.InvoiceServiceFeeRate = 0.01
			user := createPaymentRecordTestUser(t, "invoice-content")
			const initialQuota = 100_000_000
			require.NoError(t, DB.Model(user).Update("quota", initialQuota).Error)

			var input CreateInvoiceRequestInput
			if source == InvoiceSourceTypeSystemOrder {
				order := createInvoiceTestTopUp(t, user.Id, "CONTENT-ORDER", 100, common.TopUpStatusSuccess)
				input = createInvoiceRequestInput(PaymentRecordTypeTopUp, order.Id)
			} else {
				input = createManualInvoiceRequestInput("CONTENT-TRANSFER")
			}
			retired := input.InvoiceContent
			require.True(t, operation_setting.IsAllowedInvoiceContent(retired))
			const current = "新开票类目"
			_, err := operation_setting.UpdateInvoiceContentOptions(current)
			require.NoError(t, err)
			for _, tc := range []struct{ value, message string }{
				{" \t", "请选择开票类目"},
				{"从未配置", "所选开票类目无效或已停用，请刷新后重新选择"},
				{retired, "所选开票类目无效或已停用，请刷新后重新选择"},
			} {
				input.InvoiceContent = tc.value
				request, err := CreateInvoiceRequest(user.Id, input)
				require.EqualError(t, err, tc.message)
				require.Nil(t, request)
			}
			for _, table := range []any{&InvoiceRequest{}, &InvoiceRequestItem{}, &InvoiceRequestProductItem{}} {
				var count int64
				require.NoError(t, DB.Model(table).Count(&count).Error)
				require.Zero(t, count)
			}
			var balance int
			require.NoError(t, DB.Model(user).Select("quota").Scan(&balance).Error)
			require.Equal(t, initialQuota, balance)
			if source == InvoiceSourceTypeSystemOrder {
				eligible, count, err := GetEligibleInvoiceOrders(user.Id, nil)
				require.NoError(t, err)
				require.EqualValues(t, 1, count)
				require.Equal(t, input.Orders[0].Id, eligible[0].Id)
			} else {
				occupied, err := isInvoiceManualTransferOccupiedTx(DB, invoiceManualTransferFingerprint(input.ManualTransactions[0]))
				require.NoError(t, err)
				require.False(t, occupied)
			}

			// Reuse exactly the same order or bank transfer after the refusals.
			input.InvoiceContent = "  " + current + "\t"
			request, err := CreateInvoiceRequest(user.Id, input)
			require.NoError(t, err)
			require.Equal(t, current, request.InvoiceContent)
			require.Positive(t, request.ServiceFeeQuota)
			_, err = operation_setting.UpdateInvoiceContentOptions("后续类目")
			require.NoError(t, err)
			self, total, err := GetUserInvoiceRequestsByParams(user.Id, InvoiceRequestSearchParams{}, nil)
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.Len(t, self, 1)
			require.Equal(t, current, self[0].InvoiceContent)
			admin, total, err := GetAllInvoiceRequestsByParams(InvoiceRequestSearchParams{}, nil)
			require.NoError(t, err)
			require.EqualValues(t, 1, total)
			require.Len(t, admin, 1)
			require.Equal(t, current, admin[0].InvoiceContent)
			selfDetail, err := GetUserInvoiceRequestDetail(user.Id, request.Id)
			require.NoError(t, err)
			require.Equal(t, current, selfDetail.InvoiceContent)
			adminDetail, err := GetInvoiceRequestDetail(request.Id)
			require.NoError(t, err)
			require.Equal(t, current, adminDetail.InvoiceContent)
			approved, err := ApproveInvoiceRequest(request.Id, user.Id, InvoiceReviewInput{InvoiceNo: "CONTENT-APPROVED"})
			require.NoError(t, err)
			require.Equal(t, current, approved.InvoiceContent)
		})
	}
}

func TestRejectInvoiceRequestRefundsHistoricalEmptyContent(t *testing.T) {
	setupInvoiceTestDB(t)
	require.NoError(t, DB.AutoMigrate(&Log{}))
	user := createPaymentRecordTestUser(t, "legacy-invoice-owner")
	reviewer := createPaymentRecordTestUser(t, "legacy-invoice-reviewer")
	legacy := InvoiceRequest{UserId: user.Id, InvoiceContent: "", ServiceFeeQuota: 250, Status: InvoiceStatusPending}
	require.NoError(t, DB.Create(&legacy).Error)
	rejected, err := RejectInvoiceRequest(legacy.Id, reviewer.Id, "需补充资料")
	require.NoError(t, err)
	require.Equal(t, InvoiceStatusRejected, rejected.Status)
	require.Empty(t, rejected.InvoiceContent)
	_, err = RejectInvoiceRequest(legacy.Id, reviewer.Id, "再次退回")
	require.ErrorIs(t, err, ErrInvoiceRequestAlreadyReviewed)
	var balance int
	require.NoError(t, DB.Model(user).Select("quota").Scan(&balance).Error)
	require.Equal(t, user.Quota+int(legacy.ServiceFeeQuota), balance)
}
