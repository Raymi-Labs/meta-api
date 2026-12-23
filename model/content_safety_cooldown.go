package model

import (
	"errors"
	"sync"
	"time"

	"github.com/samber/hot"
	"gorm.io/gorm"
)

var errCooldownInterrupted = errors.New("content safety query interrupted")

type cooldownKey struct {
	db     *gorm.DB
	userID int
}

type cooldownRead struct {
	previous *cooldownRead
	done     chan struct{}
	until    int64
	err      error
}

func (r *cooldownRead) result(now int64) (int64, error) {
	<-r.done
	if r.err != nil || r.until <= now {
		return 0, r.err
	}
	return r.until, nil
}

var cooldowns = struct {
	sync.Mutex
	latest  map[cooldownKey]*cooldownRead
	blocked *hot.HotCache[cooldownKey, int64]
}{
	latest:  make(map[cooldownKey]*cooldownRead),
	blocked: hot.NewHotCache[cooldownKey, int64](hot.LRU, 4096).Build(),
}

// Called only after commit. Detaching the pending read prevents a pre-commit
// result from repopulating the cache after the exemption or cooldown changes.
func invalidateContentSafetyCooldown(userID int) {
	key := cooldownKey{DB, userID}
	cooldowns.Lock()
	delete(cooldowns.latest, key)
	cooldowns.blocked.Delete(key)
	cooldowns.Unlock()
}

func GetActiveContentSafetyCooldown(userID int, now int64) (int64, error) {
	if userID <= 0 {
		return 0, nil
	}
	key := cooldownKey{DB, userID}
	cooldowns.Lock()
	if until, ok := cooldowns.blocked.MustGet(key); ok && until > now {
		cooldowns.Unlock()
		return until, nil
	}
	// A request arriving after a SELECT started must not inherit its possible
	// "allow" result. Queue one follow-up SELECT and join only before it starts.
	prev := cooldowns.latest[key]
	if prev != nil && prev.previous != nil {
		cooldowns.Unlock()
		return prev.result(now)
	}
	read := &cooldownRead{previous: prev, done: make(chan struct{})}
	cooldowns.latest[key] = read
	cooldowns.Unlock()
	if prev != nil {
		<-prev.done
		cooldowns.Lock()
		read.previous = nil
		cooldowns.Unlock()
	}
	read.query(key, now)
	return read.result(now)
}

func (r *cooldownRead) query(key cooldownKey, now int64) {
	// Always release queued readers, including when a database hook panics.
	r.err = errCooldownInterrupted
	defer r.finish(key, now, time.Now().Add(time.Second))
	// Every caller compares the maximum with its own clock, even across a
	// second boundary. Neither errors nor permission to proceed are cached.
	r.err = key.db.Model(&ContentSafetyViolation{}).Select("COALESCE(MAX(cooldown_until), 0)").
		Where("user_id = ? AND cooldown_until > 0", key.userID).
		Where("EXISTS (?)", key.db.Model(&User{}).Select("1").Where("id = ? AND content_safety_whitelisted = ?", key.userID, false)).Scan(&r.until).Error
}

func (r *cooldownRead) finish(key cooldownKey, now int64, deadline time.Time) {
	cooldowns.Lock()
	latest := cooldowns.latest[key]
	if latest == r {
		delete(cooldowns.latest, key)
	}
	// A queued batch still belongs to this generation. Let the current
	// SELECT populate the cache even under continuous load, unless a write
	// detached both reads. Slow queries consume their own TTL.
	if latest == r || (latest != nil && latest.previous == r) {
		if ttl := time.Until(deadline); r.err == nil && r.until > now && ttl > 0 {
			cooldowns.blocked.SetWithTTL(key, r.until, ttl)
		} else {
			cooldowns.blocked.Delete(key)
		}
	}
	close(r.done)
	cooldowns.Unlock()
}
