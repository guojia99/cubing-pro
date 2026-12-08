package servermonitor

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"time"

	"gorm.io/gorm"
)

type Database struct {
	SizeBytes        *uint64 `json:"sizeBytes"`
	OpenConnections  int     `json:"openConnections"`
	InUseConnections int     `json:"inUseConnections"`
}

func databaseUsage(ctx context.Context, db *gorm.DB) *Database {
	if db == nil {
		return nil
	}
	pool, err := db.DB()
	if err != nil {
		return nil
	}
	stats := pool.Stats()
	usage := &Database{OpenConnections: stats.OpenConnections, InUseConnections: stats.InUse}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	if size, err := schemaSize(ctx, pool); err == nil {
		usage.SizeBytes = &size
	}
	return usage
}

func schemaSize(ctx context.Context, pool *sql.DB) (uint64, error) {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return 0, err
	}
	defer conn.Close()
	var expiry uint64
	if err := conn.QueryRowContext(ctx, "SELECT @@SESSION.information_schema_stats_expiry").Scan(&expiry); err != nil {
		return 0, err
	}
	if expiry != 0 {
		// Read current table statistics and restore the session before returning it to the pool.
		defer func() {
			resetCtx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := conn.ExecContext(resetCtx, "SET SESSION information_schema_stats_expiry = ?", expiry); err != nil {
				_ = conn.Raw(func(any) error { return driver.ErrBadConn })
			}
		}()
		if _, err := conn.ExecContext(ctx, "SET SESSION information_schema_stats_expiry = 0"); err != nil {
			return 0, err
		}
	}
	var size uint64
	err = conn.QueryRowContext(ctx, `SELECT COALESCE(SUM(COALESCE(DATA_LENGTH, 0) + COALESCE(INDEX_LENGTH, 0)), 0)
		FROM INFORMATION_SCHEMA.TABLES WHERE TABLE_SCHEMA = DATABASE() AND TABLE_TYPE = 'BASE TABLE'`).Scan(&size)
	return size, err
}
