package model

import (
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/glebarez/sqlite"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUserEmailIdentityTestDB(t *testing.T) {
	t.Helper()
	oldDB := DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
	require.NoError(t, db.AutoMigrate(&User{}))
	DB = db
	t.Cleanup(func() { DB = oldDB })
}

func TestExactEmailMatchesRejectsCollationLookalikes(t *testing.T) {
	candidates := []User{
		{Id: 1, Email: "victim@example.com"},
		{Id: 2, Email: "víctim@example.com"},
	}
	matches := exactEmailMatches(candidates, NormalizeEmail("VICTIM@example.com"))
	require.Len(t, matches, 1)
	require.Equal(t, 1, matches[0].Id)
}

func TestGetUniqueUserByEmailIsCaseInsensitiveAndFailsClosedOnDuplicates(t *testing.T) {
	setupUserEmailIdentityTestDB(t)
	require.NoError(t, DB.Create(&User{Id: 1, Username: "first", Email: "User@Example.com", Password: "hash", AffCode: "aff-first"}).Error)

	user, err := GetUniqueUserByEmail(" user@example.COM ")
	require.NoError(t, err)
	require.Equal(t, 1, user.Id)

	require.NoError(t, DB.Create(&User{Id: 2, Username: "second", Email: "user@example.com", Password: "hash", AffCode: "aff-second"}).Error)
	_, err = GetUniqueUserByEmail("USER@example.com")
	require.ErrorIs(t, err, ErrEmailAmbiguous)
}

func TestResetUserPasswordByEmailUpdatesOnlyUniqueUserID(t *testing.T) {
	setupUserEmailIdentityTestDB(t)
	oldHash, err := common.Password2Hash("old-password")
	require.NoError(t, err)
	user := User{Id: 7, Username: "reset-user", Email: "Stored@Example.com", Password: oldHash, AffCode: "aff-reset"}
	require.NoError(t, DB.Create(&user).Error)

	require.NoError(t, ResetUserPasswordByEmail("stored@example.COM", "new-password"))
	var updated User
	require.NoError(t, DB.First(&updated, 7).Error)
	require.True(t, common.ValidatePasswordAndHash("new-password", updated.Password))
}

func TestRegistrationEmailCanonicalGmailDedupAndExactLookupBoundary(t *testing.T) {
	if os.Getenv("EMAIL_IDENTITY_TEST_DSN") == "" {
		setupUserEmailIdentityTestDB(t)
	} else {
		// Optional empty disposable MySQL or PostgreSQL database.
		oldDB, sqliteFlag, mysqlFlag, pgFlag := DB, common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL
		common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = false, false, false
		t.Cleanup(func() {
			DB, common.UsingSQLite, common.UsingMySQL, common.UsingPostgreSQL = oldDB, sqliteFlag, mysqlFlag, pgFlag
			initCol()
		})
		db, err := chooseDB("EMAIL_IDENTITY_TEST_DSN", false)
		require.NoError(t, err)
		sqlDB, err := db.DB()
		require.NoError(t, err)
		t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
		tables, err := db.Migrator().GetTables()
		require.NoError(t, err)
		require.Empty(t, tables, "requires an empty disposable database")
		require.NoError(t, db.AutoMigrate(&User{}))
		DB = db
	}
	oldAliasRestriction, oldRedis := common.EmailAliasRestrictionEnabled, common.RedisEnabled
	common.EmailAliasRestrictionEnabled, common.RedisEnabled = true, false
	t.Cleanup(func() { common.EmailAliasRestrictionEnabled, common.RedisEnabled = oldAliasRestriction, oldRedis })

	users := []User{
		{Id: 1, Username: "dotted_gmail", Email: "First.Last@gmail.com", Password: "hash", AffCode: "aff-1"},
		{Id: 2, Username: "legacy_plus", Email: "legacy.user+old@gmail.com", Password: "hash", AffCode: "aff-2"},
		{Id: 3, Username: "googlemail_user", Email: "alt.box@googlemail.com", Password: "hash", AffCode: "aff-3"},
		{Id: 4, Username: "deleted_gmail", Email: "deleted.box@gmail.com", Password: "hash", AffCode: "aff-4"},
		{Id: 5, Username: "lookalike_domain", Email: "other.box@g.mail.com", Password: "hash", AffCode: "aff-5"},
		{Id: 6, Username: "outlook_dotted", Email: "first.last@outlook.com", Password: "hash", AffCode: "aff-6"},
		{Id: 7, Username: "accent", Email: "víc.tim@gmail.com", Password: "hash", AffCode: "aff-7"},
		{Id: 8, Username: "legacy", Email: "te.st+v.1@GoogleMail.com", Password: "hash", AffCode: "aff-8"},
		{Id: 9, Username: "paid", Password: "hash", AffCode: "aff-9", Quota: 1234, TransferableQuota: 117, PulseFundingEpoch: 3, PulsePaidQuota: 770},
	}
	require.NoError(t, DB.Create(&users).Error)
	require.NoError(t, DB.Delete(&users[3]).Error)

	// Gmail dot, googlemail.com, legacy +tag, and soft-deleted variants conflict.
	for _, variant := range []string{
		"firstlast@gmail.com",
		"f.i.r.s.t.l.a.s.t@gmail.com",
		"FIRST.LAST@googlemail.com",
		"l.e.g.a.c.y.user@gmail.com",
		"altbox@gmail.com",
		"deletedbox@gmail.com",
		"test@gmail.com",
	} {
		taken, err := IsRegistrationEmailTaken(variant)
		require.NoError(t, err, "variant=%s", variant)
		require.True(t, taken, "expected conflict for %s", variant)

		conflict, err := CheckUserRegisterConflict("brand_new_user", variant)
		require.NoError(t, err, "variant=%s", variant)
		require.Equal(t, UserRegisterConflictEmail, conflict, "variant=%s", variant)
	}

	// Look-alike non-Gmail domains and Outlook dot differences must not false-positive.
	for _, distinct := range []string{
		"otherbox@gmail.com",
		"firstlast@outlook.com",
		"fresh.user@gmail.com",
		"victim@gmail.com",
	} {
		taken, err := IsRegistrationEmailTaken(distinct)
		require.NoError(t, err, "distinct=%s", distinct)
		require.False(t, taken, "unexpected conflict for %s", distinct)
	}

	// Self-exclusion on bind allows the owner while blocking other users.
	takenByOther, err := IsRegistrationEmailTakenByOther("firstlast@gmail.com", 1)
	require.NoError(t, err)
	require.False(t, takenByOther)

	takenByOther, err = IsRegistrationEmailTakenByOther("firstlast@gmail.com", 99)
	require.NoError(t, err)
	require.True(t, takenByOther)
	takenByOther, err = IsRegistrationEmailTakenByOther("deletedbox@gmail.com", 4)
	require.NoError(t, err)
	require.True(t, takenByOther)

	require.NoError(t, BindUserEmail(9, "paid.account@gmail.com"))
	require.NoError(t, BindUserEmail(9, "paid.account@gmail.com"))
	var paid User
	require.NoError(t, DB.First(&paid, 9).Error)
	require.Equal(t, "paid.account@gmail.com", paid.Email)
	require.Equal(t, 1234, paid.Quota)
	require.Equal(t, 117, paid.TransferableQuota)
	require.Equal(t, uint64(3), paid.PulseFundingEpoch)
	require.Equal(t, int64(770), paid.PulsePaidQuota)
	require.ErrorIs(t, BindUserEmail(4, "deleted@gmail.com"), ErrUserDisabled)

	// Account lookup (login / password reset) must stay exact lowercase match.
	_, err = GetUniqueUserByEmail("firstlast@gmail.com")
	require.ErrorIs(t, err, ErrEmailNotFound)

	exactUser, err := GetUniqueUserByEmail("first.last@gmail.com")
	require.NoError(t, err)
	require.Equal(t, 1, exactUser.Id)

	// Disabling EmailAliasRestrictionEnabled restores exact-only conflict matching.
	common.EmailAliasRestrictionEnabled = false
	taken, err := IsRegistrationEmailTaken("firstlast@gmail.com")
	require.NoError(t, err)
	require.False(t, taken)
}

func TestBindUserEmailPreservesPendingCachedQuota(t *testing.T) {
	setupUserEmailIdentityTestDB(t)
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	oldRedis, oldClient := common.RedisEnabled, common.RDB
	common.RedisEnabled, common.RDB = true, client
	t.Cleanup(func() {
		common.RedisEnabled, common.RDB = oldRedis, oldClient
		require.NoError(t, client.Close())
	})
	require.NoError(t, DB.Create(&User{Id: 17, Username: "pending", Quota: 500}).Error)
	key := getUserCacheKey(17)
	server.HSet(key, "Quota", "400", "Email", "old@example.com")
	server.SetTTL(key, time.Hour)
	require.NoError(t, BindUserEmail(17, "new.email@gmail.com"))
	require.Equal(t, "new.email@gmail.com", server.HGet(key, "Email"))
	require.Equal(t, "400", server.HGet(key, "Quota"))
}
