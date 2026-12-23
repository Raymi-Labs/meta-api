package model

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Budget for both slots during a blue/green rollout, reserving a quarter for
// other clients. Different DSNs can still point to the same MySQL server.
func mysqlPoolBudget(limit int, separateLogPool bool) int {
	pools := 2
	if separateLogPool {
		pools *= 2
	}
	return min(1000, max(1, limit*3/(4*pools)))
}

func configureSQLPool(db *sql.DB, dialect string) {
	maxOpen, defaultIdle := 1000, 100
	if dialect == "mysql" {
		logDSN := os.Getenv("LOG_SQL_DSN")
		twoPools := common.UsingMySQL && logDSN != "" && !strings.HasPrefix(logDSN, "local") &&
			!strings.HasPrefix(logDSN, "postgres://") && !strings.HasPrefix(logDSN, "postgresql://")
		var limit int
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		err := db.QueryRowContext(ctx, "SELECT @@GLOBAL.max_connections").Scan(&limit)
		cancel()
		if err != nil || limit <= 0 {
			common.SysLog("MySQL max_connections unavailable; assuming 151 for automatic pool sizing")
			limit = 151
		}
		budget := mysqlPoolBudget(limit, twoPools)
		maxOpen = common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", 0)
		if maxOpen <= 0 || maxOpen >= limit {
			if maxOpen >= limit {
				common.SysLog("SQL_MAX_OPEN_CONNS reaches MySQL connection limit; using automatic pool sizing")
			}
			maxOpen = budget
			defaultIdle = min(defaultIdle, max(1, maxOpen/4))
		} else if maxOpen > budget {
			common.SysLog(fmt.Sprintf("SQL_MAX_OPEN_CONNS=%d exceeds the automatic per-pool budget of %d; check combined usage during rollout", maxOpen, budget))
		}
		common.SysLog(fmt.Sprintf("MySQL connection pool: max_open=%d, server_limit=%d, separate_mysql_log_pool=%t", maxOpen, limit, twoPools))
	} else {
		maxOpen = common.GetEnvOrDefault("SQL_MAX_OPEN_CONNS", maxOpen)
	}
	db.SetMaxOpenConns(maxOpen)
	db.SetMaxIdleConns(common.GetEnvOrDefault("SQL_MAX_IDLE_CONNS", defaultIdle))
	db.SetConnMaxLifetime(time.Second * time.Duration(common.GetEnvOrDefault("SQL_MAX_LIFETIME", 60)))
}
