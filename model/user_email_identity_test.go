package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUserEmailIdentityTestDB(t *testing.T) {
	t.Helper()
	oldDB := DB
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	require.NoError(t, err)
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
