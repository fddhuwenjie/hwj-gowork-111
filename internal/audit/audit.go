// Package audit 在事务内写入审计日志。
package audit

import (
	"context"
	"fmt"
	"time"

	"gasstorage/internal/store"
)

// Entry 审计条目。
type Entry struct {
	At       time.Time
	Actor    string
	Action   string
	Entity   string
	EntityID string
	Detail   string
}

// Recorder 审计写入器。
type Recorder struct{}

// NewRecorder 创建审计写入器。
func NewRecorder() *Recorder { return &Recorder{} }

// Record 在给定 Querier（通常为事务）内写入审计日志。
func (r *Recorder) Record(ctx context.Context, q store.Querier, e Entry) error {
	const stmt = `INSERT INTO audit_log(at, actor, action, entity, entity_id, detail) VALUES(?,?,?,?,?,?)`
	_, err := q.ExecContext(ctx, stmt,
		e.At.UTC().Format(time.RFC3339Nano), e.Actor, e.Action, e.Entity, e.EntityID, e.Detail)
	if err != nil {
		return fmt.Errorf("写入审计日志失败: %w", err)
	}
	return nil
}

// List 分页查询审计日志（稳定分页）。
func (r *Recorder) List(ctx context.Context, q store.Querier, afterID int64, limit int) ([]Entry, int64, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT id, at, actor, action, entity, entity_id, detail FROM audit_log WHERE id > ? ORDER BY id ASC LIMIT ?`,
		afterID, limit+1)
	if err != nil {
		return nil, 0, fmt.Errorf("查询审计日志失败: %w", err)
	}
	defer rows.Close()
	var out []Entry
	var ids []int64
	for rows.Next() {
		var id int64
		var e Entry
		var at string
		if err := rows.Scan(&id, &at, &e.Actor, &e.Action, &e.Entity, &e.EntityID, &e.Detail); err != nil {
			return nil, 0, err
		}
		e.At, _ = time.Parse(time.RFC3339Nano, at)
		out = append(out, e)
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var next int64
	if len(out) > limit {
		out = out[:limit]
		next = ids[limit-1]
	}
	return out, next, nil
}
