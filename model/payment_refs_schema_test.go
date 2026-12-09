package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestPaymentRefsSchemaAcrossDialects(t *testing.T) {
	base, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	conn, err := base.DB()
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })
	for _, d := range []gorm.Dialector{base.Dialector, mysql.New(mysql.Config{Conn: conn, SkipInitializeWithVersion: true}), postgres.New(postgres.Config{Conn: conn})} {
		t.Run(d.Name(), func(t *testing.T) {
			db, err := gorm.Open(d, &gorm.Config{DryRun: true, DisableAutomaticPing: true, SkipDefaultTransaction: true})
			require.NoError(t, err)
			for _, m := range []any{&TopUp{}, &SubscriptionOrder{}, &InvoiceRequestItem{}} {
				stmt := &gorm.Statement{DB: db}
				require.NoError(t, stmt.Parse(m))
				for col, want := range map[string]string{"provider_trade_no": "varchar(255)", "channel_trade_no": "varchar(255)", "actual_payment_method": "varchar(50)"} {
					f := stmt.Schema.LookUpField(col)
					require.NotNil(t, f)
					require.Equal(t, want, d.DataTypeOf(f))
					require.True(t, f.NotNull)
					require.True(t, f.HasDefaultValue)
					require.Equal(t, "", f.DefaultValueInterface)
					if col != "actual_payment_method" {
						idx := stmt.Schema.LookIndex(f.Name)
						require.NotNil(t, idx)
						// Keep the index within the 767-byte limit of older utf8mb4 InnoDB tables.
						require.Equal(t, 191, idx.Fields[0].Length)
					}
				}
			}
		})
	}
}
