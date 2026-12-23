package model

import (
	"sync"

	"github.com/QuantumNous/new-api/common"
)

type mysqlUserWrite struct {
	mu   sync.Mutex
	refs int // current writer and waiters, protected by mysqlUserWrites.Mutex
}

var mysqlUserWrites = struct {
	sync.Mutex
	active map[int]*mysqlUserWrite
}{active: make(map[int]*mysqlUserWrite)}

// withUserWrite queues contending wallet and usage writes before taking a MySQL
// connection. Only call from top-level writes, never while holding a connection
// or transaction. SQL row locks still serialize other processes and writers.
func withUserWrite(userID int, write func() error) error {
	if !common.UsingMySQL {
		return write()
	}

	mysqlUserWrites.Lock()
	entry := mysqlUserWrites.active[userID]
	if entry == nil {
		entry = &mysqlUserWrite{}
		mysqlUserWrites.active[userID] = entry
	}
	entry.refs++
	mysqlUserWrites.Unlock()

	entry.mu.Lock()
	defer func() {
		entry.mu.Unlock()
		mysqlUserWrites.Lock()
		entry.refs--
		if entry.refs == 0 {
			delete(mysqlUserWrites.active, userID)
		}
		mysqlUserWrites.Unlock()
	}()
	return write()
}
