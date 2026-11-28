package common

import (
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestConsumeVerificationCodeIsSingleUse(t *testing.T) {
	key := "single-use-" + GenerateVerificationCode(0)
	code := GenerateVerificationCode(0)
	RegisterVerificationCodeWithKey(key, code, PasswordResetPurpose)
	t.Cleanup(func() { DeleteKey(key, PasswordResetPurpose) })

	var successes int32
	var wait sync.WaitGroup
	for range 32 {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if ConsumeCodeWithKey(key, code, PasswordResetPurpose) {
				atomic.AddInt32(&successes, 1)
			}
		}()
	}
	wait.Wait()
	require.Equal(t, int32(1), successes)
	require.False(t, ConsumeCodeWithKey(key, code, PasswordResetPurpose))
}

func TestDeleteVerificationCodeDoesNotRemoveNewerValue(t *testing.T) {
	key := "compare-delete-" + GenerateVerificationCode(0)
	oldCode := GenerateVerificationCode(0)
	newCode := GenerateVerificationCode(0)
	RegisterVerificationCodeWithKey(key, oldCode, PasswordResetPurpose)
	RegisterVerificationCodeWithKey(key, newCode, PasswordResetPurpose)
	t.Cleanup(func() { DeleteKey(key, PasswordResetPurpose) })

	require.False(t, DeleteCodeWithKey(key, oldCode, PasswordResetPurpose))
	require.True(t, ConsumeCodeWithKey(key, newCode, PasswordResetPurpose))
}
