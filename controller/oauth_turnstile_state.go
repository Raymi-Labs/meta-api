package controller

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const (
	oauthTurnstileStateTTL         = 10 * time.Minute
	oauthTurnstileStateRedisPrefix = "oauth:turnstile_state:"
	oauthTurnstileStateMaxInMemory = 10000
)

var (
	oauthTurnstileStateMu     sync.Mutex
	oauthTurnstileStateMemory = make(map[string]time.Time)
)

func generateOAuthState() string {
	buf := make([]byte, 18)
	rand.Read(buf)
	return base64.RawURLEncoding.EncodeToString(buf)
}

func issueOAuthState(ctx context.Context, verified bool) string {
	state := generateOAuthState()
	if !verified {
		return state
	}
	if common.RedisEnabled && common.RDB != nil {
		rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		err := common.RDB.Set(rctx, oauthTurnstileStateRedisPrefix+state, "1", oauthTurnstileStateTTL).Err()
		cancel()
		if err == nil {
			return state
		}
		// A timed-out SET might have succeeded. Never hand out a state that
		// could then be consumed once in Redis and again in memory.
		common.SysError(fmt.Sprintf("OAuth state Redis write failed, falling back to memory: %v", err))
		state = generateOAuthState()
	}

	now := time.Now()
	oauthTurnstileStateMu.Lock()
	defer oauthTurnstileStateMu.Unlock()
	if len(oauthTurnstileStateMemory) >= oauthTurnstileStateMaxInMemory {
		for k, exp := range oauthTurnstileStateMemory {
			if !now.Before(exp) {
				delete(oauthTurnstileStateMemory, k)
			}
		}
		if len(oauthTurnstileStateMemory) >= oauthTurnstileStateMaxInMemory {
			return ""
		}
	}
	oauthTurnstileStateMemory[state] = now.Add(oauthTurnstileStateTTL)
	return state
}

func consumeOAuthTurnstileState(ctx context.Context, state string) bool {
	if state == "" {
		return false
	}
	if common.RedisEnabled && common.RDB != nil {
		rctx, cancel := context.WithTimeout(ctx, 3*time.Second)
		deleted, err := common.RDB.Del(rctx, oauthTurnstileStateRedisPrefix+state).Result()
		cancel()
		if err == nil && deleted > 0 {
			return true
		}
		if err != nil {
			common.SysError(fmt.Sprintf("consumeOAuthTurnstileState redis failed, checking memory fallback: %v", err))
		}
	}

	now := time.Now()
	oauthTurnstileStateMu.Lock()
	defer oauthTurnstileStateMu.Unlock()
	expiry, ok := oauthTurnstileStateMemory[state]
	if !ok {
		return false
	}
	delete(oauthTurnstileStateMemory, state)
	return now.Before(expiry)
}
