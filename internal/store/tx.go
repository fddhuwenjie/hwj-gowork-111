package store

import (
	"context"
	"database/sql"
	"fmt"
)

// Querier 抽象 *sql.DB 与 *sql.Tx 的通用查询接口。
type Querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// TxManager 事务管理器，保证提交/完整回滚。
type TxManager struct {
	db *sql.DB
}

// NewTxManager 创建事务管理器。
func NewTxManager(db *sql.DB) *TxManager { return &TxManager{db: db} }

// DB 返回底层连接（只读场景）。
func (m *TxManager) DB() *sql.DB { return m.db }

// WithTx 在事务中执行 fn；fn 返回错误则完整回滚，否则提交。
func (m *TxManager) WithTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	tx, err := m.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}
	if err := fn(tx); err != nil {
		if rbErr := tx.Rollback(); rbErr != nil {
			return fmt.Errorf("事务回滚失败（原始错误: %v）: %w", err, rbErr)
		}
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("事务提交失败: %w", err)
	}
	return nil
}
