package common

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/require"
)

func leaseFixture(t *testing.T) (*miniredis.Miniredis, masterLeaseOptions) {
	t.Helper()
	srv := miniredis.RunT(t)
	oldClient, oldMaster, oldRedis := RDB, IsMasterNode, RedisEnabled
	client := redis.NewClient(&redis.Options{Addr: srv.Addr()})
	RDB, IsMasterNode, RedisEnabled = client, true, true
	t.Cleanup(func() { client.Close(); RDB, IsMasterNode, RedisEnabled = oldClient, oldMaster, oldRedis })
	return srv, masterLeaseOptions{key: "test:master", ttl: time.Second, renew: 20 * time.Millisecond, poll: 10 * time.Millisecond}
}

func TestMasterLeaseHandoff(t *testing.T) {
	srv, opt := leaseFixture(t)
	ctx := context.Background()
	var first, next atomic.Int32
	a := startMasterLease(ctx, opt, func() { first.Add(1) })
	defer a.Release(ctx)
	require.EqualValues(t, 1, first.Load(), "startup must acquire synchronously")
	token, err := srv.Get(opt.key)
	require.NoError(t, err)
	require.Regexp(t, "^[a-f0-9]{32}$", token)
	b := startMasterLease(ctx, opt, func() { next.Add(1) })
	defer b.Release(ctx)
	require.Never(t, func() bool { return next.Load() != 0 }, 50*time.Millisecond, 5*time.Millisecond)
	var callers sync.WaitGroup
	for range 4 {
		callers.Add(1)
		go func() { defer callers.Done(); a.Release(ctx) }()
	}
	callers.Wait()
	require.Eventually(t, func() bool { return next.Load() == 1 }, 2*time.Second, 5*time.Millisecond)
	a.Release(ctx)
	require.True(t, srv.Exists(opt.key))
	require.NotEqual(t, token, b.token)
	b.Release(ctx)
	require.False(t, srv.Exists(opt.key))
}

func TestMasterLeaseExpiryAfterCrash(t *testing.T) {
	srv, opt := leaseFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := startMasterLease(ctx, opt, func() {})
	cancel()
	<-a.done // no DEL on simulated crash
	var calls atomic.Int32
	b := startMasterLease(context.Background(), opt, func() { calls.Add(1) })
	defer b.Release(context.Background())
	require.Zero(t, calls.Load())
	srv.FastForward(opt.ttl + time.Millisecond)
	require.Eventually(t, func() bool { return calls.Load() == 1 }, time.Second, time.Millisecond)
	a.Release(context.Background())
	v, err := srv.Get(opt.key)
	require.NoError(t, err)
	require.Equal(t, b.token, v)
}

func TestMasterLeaseRenewsAndReclaimsWithoutRelaunch(t *testing.T) {
	srv, opt := leaseFixture(t)
	var calls atomic.Int32
	l := startMasterLease(context.Background(), opt, func() { calls.Add(1) })
	defer l.Release(context.Background())
	srv.FastForward(opt.ttl / 2)
	require.Eventually(t, func() bool { return srv.TTL(opt.key) == opt.ttl }, time.Second, time.Millisecond)
	srv.FlushAll()
	require.Eventually(t, func() bool { v, _ := srv.Get(opt.key); return v == l.token }, time.Second, time.Millisecond)
	require.EqualValues(t, 1, calls.Load())
}

func TestMasterLeaseRolesAndNoRedis(t *testing.T) {
	srv, _ := leaseFixture(t)
	t.Setenv("MASTER_LEASE_KEY", "test:custom")
	t.Setenv("MASTER_LEASE_FENCE_FILE", "")
	ctx := context.Background()
	n := 0
	IsMasterNode = false
	StartMasterLease(ctx, func() { n++ }).Release(ctx)
	require.Zero(t, n)
	IsMasterNode = true
	l := StartMasterLease(ctx, func() { n++ })
	require.Equal(t, 1, n)
	require.True(t, srv.Exists("test:custom"))
	l.Release(ctx)
	RedisEnabled = false
	StartMasterLease(ctx, func() { n++ }).Release(ctx)
	require.Equal(t, 2, n)
	RedisEnabled = true
	RDB = nil
	StartMasterLease(ctx, func() { n++ }).Release(ctx)
	require.Equal(t, 3, n)
}

// The non-cancellable schedulers must not overlap the next slot during a slow
// final flush, even after DEL or a Redis restart. Only process exit drops flock.
func TestMasterLeaseProcessFence(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("single-host release platform")
	}
	if os.Getenv("NEWAPI_LEASE_CHILD_FIXTURE") == "1" {
		IsMasterNode, RedisEnabled = true, true
		RDB = redis.NewClient(&redis.Options{Addr: os.Getenv("NEWAPI_FIXTURE_REDIS")})
		defer RDB.Close()
		r := bufio.NewScanner(os.Stdin)
		l := StartMasterLease(context.Background(), func() { fmt.Println("acquired") })
		if !r.Scan() {
			t.Fatal("missing release request")
		}
		l.Release(context.Background())
		fmt.Println("released")
		if !r.Scan() {
			t.Fatal("missing exit request")
		}
		return
	}
	srv, _ := leaseFixture(t)
	path := filepath.Join(t.TempDir(), "owner.lock")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	child := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestMasterLeaseProcessFence$")
	child.Env = append(os.Environ(), "NEWAPI_LEASE_CHILD_FIXTURE=1", "NEWAPI_FIXTURE_REDIS="+srv.Addr(), "MASTER_LEASE_KEY=fixture:fence", "MASTER_LEASE_FENCE_FILE="+path)
	in, err := child.StdinPipe()
	require.NoError(t, err)
	defer in.Close()
	out, err := child.StdoutPipe()
	require.NoError(t, err)
	child.Stderr = os.Stderr
	require.NoError(t, child.Start())
	defer func() {
		if child.ProcessState == nil {
			_ = child.Process.Kill()
			_ = child.Wait()
		}
	}()
	lines := bufio.NewScanner(out)
	require.True(t, lines.Scan())
	require.Equal(t, "acquired", lines.Text())
	srv.FlushAll()
	_, err = fmt.Fprintln(in, "release")
	require.NoError(t, err)
	require.True(t, lines.Scan())
	require.Equal(t, "released", lines.Text())
	unlock, err := tryMasterFence(path)
	require.NoError(t, err)
	require.Nil(t, unlock, "workers still live until process exit")
	_, err = fmt.Fprintln(in, "exit")
	require.NoError(t, err)
	require.NoError(t, child.Wait())
	unlock, err = tryMasterFence(path)
	require.NoError(t, err)
	require.NotNil(t, unlock)
	unlock()
}
