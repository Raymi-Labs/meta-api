package common

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"sync"
	"time"

	"github.com/go-redis/redis/v8"
)

// MasterLease elects the process that starts the master-only schedulers. Its
// context is independent of HTTP signal notification: renew throughout drain.
type MasterLease struct {
	client     *redis.Client
	key, token string
	cancel     context.CancelFunc
	done       chan struct{}
	once       sync.Once
}

type masterLeaseOptions struct {
	key, fenceFile   string
	ttl, renew, poll time.Duration
}

var extendMasterLease = redis.NewScript(`if redis.call('get',KEYS[1]) == ARGV[1] then return redis.call('pexpire',KEYS[1],ARGV[2]) else return 0 end`)
var deleteMasterLease = redis.NewScript(`if redis.call('get',KEYS[1]) == ARGV[1] then return redis.call('del',KEYS[1]) else return 0 end`)

// Installed by platforms supporting a shared-inode process lifetime fence.
var tryMasterFence = func(path string) (func(), error) {
	return nil, errors.New("master process fence unsupported on this platform")
}

func StartMasterLease(ctx context.Context, onAcquired func()) *MasterLease {
	return startMasterLease(ctx, masterLeaseOptions{
		key:       GetEnvOrDefaultString("MASTER_LEASE_KEY", "newapi:master:lease"),
		fenceFile: os.Getenv("MASTER_LEASE_FENCE_FILE"),
		ttl:       45 * time.Second, renew: 10 * time.Second, poll: 2 * time.Second,
	}, onAcquired)
}

func startMasterLease(parent context.Context, opt masterLeaseOptions, onAcquired func()) *MasterLease {
	l := &MasterLease{}
	if !IsMasterNode || parent.Err() != nil {
		return l
	}
	if !RedisEnabled || RDB == nil {
		l.once.Do(onAcquired)
		return l
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		FatalLog("cannot generate master lease owner token")
	}
	ctx, cancel := context.WithCancel(parent)
	l.client, l.key, l.token = RDB, opt.key, hex.EncodeToString(token[:])
	l.cancel, l.done = cancel, make(chan struct{})
	activated := false
	claim := func() bool {
		if ctx.Err() != nil {
			return false
		}
		var unlock func()
		if opt.fenceFile != "" && !activated {
			var err error
			unlock, err = tryMasterFence(opt.fenceFile)
			if err != nil {
				SysError("cannot lock shared master process fence: " + err.Error())
			}
			if unlock == nil {
				return false
			}
		}
		err := l.client.Do(ctx, "SET", l.key, l.token, "NX", "PX", opt.ttl.Milliseconds()).Err()
		if err != nil || ctx.Err() != nil {
			if unlock != nil {
				unlock()
			}
			if err != nil && err != redis.Nil && ctx.Err() == nil {
				SysError("cannot acquire master lease: " + err.Error())
			}
			return false
		}
		// Do not unlock the shared inode after activation, even at Release:
		// legacy uncancellable workers live until process exit. The kernel
		// releases this last fence on exit (including SIGKILL).
		activated = true
		l.once.Do(onAcquired)
		return true
	}
	held := claim() // No polling delay on ordinary startup.
	go func() {
		defer close(l.done)
		for {
			delay := opt.poll
			if held {
				delay = opt.renew
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			if held {
				n, err := extendMasterLease.Run(ctx, l.client, []string{l.key}, l.token, opt.ttl.Milliseconds()).Int64()
				if err != nil {
					if ctx.Err() == nil {
						SysError("cannot renew master lease: " + err.Error())
					}
					continue
				}
				if n != 0 {
					continue
				}
			}
			held = claim() // Redis may have restarted and lost its volatile key.
		}
	}()
	return l
}

func (l *MasterLease) Release(ctx context.Context) {
	if l == nil || l.cancel == nil {
		return
	}
	l.cancel()
	select {
	case <-l.done:
	case <-ctx.Done():
		SysError("master lease worker did not stop before release deadline")
		return
	}
	// Repeated calls, including a former holder after takeover, are harmless.
	if err := deleteMasterLease.Run(ctx, l.client, []string{l.key}, l.token).Err(); err != nil {
		SysError("cannot release master lease: " + err.Error())
	}
}
