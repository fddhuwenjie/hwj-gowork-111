// Package store 负责 SQLite 连接、schema 迁移与事务管理。
package store

import (
	"context"
	"database/sql"
	"fmt"

	_ "modernc.org/sqlite"
)

// Open 打开真实 SQLite 文件数据库并应用连接参数。
// path 必须是文件路径，禁止 ":memory:"。
func Open(path string) (*sql.DB, error) {
	if path == "" || path == ":memory:" {
		return nil, fmt.Errorf("SQLite 路径必须是真实文件，收到: %q", path)
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("打开 SQLite 失败: %w", err)
	}
	// SQLite 单写者：限制连接池避免 database is locked。
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("连接 SQLite 失败: %w", err)
	}
	return db, nil
}

// Ping 供健康检查使用。
func Ping(ctx context.Context, db *sql.DB) error {
	return db.PingContext(ctx)
}
