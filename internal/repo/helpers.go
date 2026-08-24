// Package repo 提供各实体的 SQLite 仓储实现。
package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// timeToStr 时间入库格式化。
func timeToStr(t time.Time) string { return domain.FormatTime(t) }

// strToTime 出库时间解析。
func strToTime(s string) time.Time {
	t, _ := domain.ParseTime(s)
	return t
}

// nullTimeToStr 可空时间格式化。
func nullTimeToStr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return domain.FormatTime(*t)
}

// scanNullTime 扫描可空时间。
func scanNullTime(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := strToTime(ns.String)
	return &t
}

// execOptimistic 执行带 version 条件的更新；0 行受影响视为乐观锁冲突。
func execOptimistic(ctx context.Context, q store.Querier, query string, args ...any) error {
	res, err := q.ExecContext(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("更新失败: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.VersionConflict("版本冲突或记录不存在，请刷新后重试")
	}
	return nil
}

// getOne 查询单行；不存在返回 not_found。
func getOne(ctx context.Context, q store.Querier, entity string, id int64,
	query string, scan func(row *sql.Row) error) error {
	row := q.QueryRowContext(ctx, query, id)
	if err := scan(row); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.NotFound("%s %d 不存在", entity, id)
		}
		return err
	}
	return nil
}

// listPage 通用稳定分页查询：WHERE id > ? ORDER BY id ASC LIMIT ?(+1)。
func listPage[T any](ctx context.Context, q store.Querier, query string, args []any,
	limit int, scan func(rows *sql.Rows) (T, int64, error)) ([]T, int64, error) {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var items []T
	var ids []int64
	for rows.Next() {
		item, id, err := scan(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, item)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var next int64
	if len(items) > limit {
		items = items[:limit]
		next = ids[limit-1]
	}
	return items, next, nil
}
