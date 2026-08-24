package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// JobRepo 后台作业记录仓储（支持重试与重启恢复）。
type JobRepo struct{}

// NewJobRepo 创建作业仓储。
func NewJobRepo() *JobRepo { return &JobRepo{} }

const jobCols = `id, job_kind, payload, status, attempts, max_attempts, run_at, last_error, created_at, updated_at`

func scanJob(row interface{ Scan(...any) error }) (*domain.JobRecord, error) {
	var j domain.JobRecord
	var runAt, created, updated string
	err := row.Scan(&j.ID, &j.JobKind, &j.Payload, &j.Status, &j.Attempts, &j.MaxAttempts,
		&runAt, &j.LastError, &created, &updated)
	if err != nil {
		return nil, err
	}
	j.RunAt, j.CreatedAt, j.UpdatedAt = strToTime(runAt), strToTime(created), strToTime(updated)
	return &j, nil
}

// Enqueue 登记新作业。
func (r *JobRepo) Enqueue(ctx context.Context, q store.Querier, j *domain.JobRecord) error {
	now := timeToStr(j.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO job_record(job_kind, payload, status, attempts, max_attempts, run_at, created_at, updated_at)
		 VALUES(?,?,?,0,?,?,?,?)`,
		string(j.JobKind), j.Payload, string(j.Status), j.MaxAttempts, timeToStr(j.RunAt), now, now)
	if err != nil {
		return err
	}
	j.ID, _ = res.LastInsertId()
	return nil
}

// Claim 抢占一个到期作业：pending 到期或 failed 且可重试。
// 返回 nil 表示暂无作业。
func (r *JobRepo) Claim(ctx context.Context, q store.Querier, now string) (*domain.JobRecord, error) {
	row := q.QueryRowContext(ctx,
		`SELECT `+jobCols+` FROM job_record
		 WHERE (status = 'pending' AND run_at <= ?)
		    OR (status = 'failed' AND attempts < max_attempts AND run_at <= ?)
		 ORDER BY id ASC LIMIT 1`, now, now)
	j, err := scanJob(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	res, err := q.ExecContext(ctx,
		`UPDATE job_record SET status='running', attempts=attempts+1, updated_at=? WHERE id=? AND status IN ('pending','failed')`,
		now, j.ID)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, nil
	}
	j.Status = domain.JobRunning
	j.Attempts++
	return j, nil
}

// Succeed 标记成功。
func (r *JobRepo) Succeed(ctx context.Context, q store.Querier, id int64, now string) error {
	_, err := q.ExecContext(ctx,
		`UPDATE job_record SET status='succeeded', last_error='', updated_at=? WHERE id=?`, now, id)
	return err
}

// Fail 标记失败并安排退避重试；超过最大次数保持 failed（不再重试）。
func (r *JobRepo) Fail(ctx context.Context, q store.Querier, j *domain.JobRecord, errMsg, nextRunAt, now string) error {
	_, err := q.ExecContext(ctx,
		`UPDATE job_record SET status='failed', last_error=?, run_at=?, updated_at=? WHERE id=?`,
		errMsg, nextRunAt, now, j.ID)
	return err
}

// ResetStaleRunning 重启恢复：把中断的 running 记录复位为 pending。
func (r *JobRepo) ResetStaleRunning(ctx context.Context, q store.Querier, now string) (int64, error) {
	res, err := q.ExecContext(ctx,
		`UPDATE job_record SET status='pending', updated_at=? WHERE status='running'`, now)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ExistsPending 同类作业是否存在未完成记录。
func (r *JobRepo) ExistsPending(ctx context.Context, q store.Querier, kind string) (bool, error) {
	var n int
	err := q.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM job_record WHERE job_kind = ? AND status IN ('pending','running','failed')`, kind).Scan(&n)
	return n > 0, err
}

// List 作业记录分页。
func (r *JobRepo) List(ctx context.Context, q store.Querier, p domain.PageParams) ([]domain.JobRecord, int64, error) {
	return listPage[domain.JobRecord](ctx, q,
		`SELECT `+jobCols+` FROM job_record WHERE id > ? ORDER BY id ASC LIMIT ?`,
		[]any{p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.JobRecord, int64, error) {
			j, err := scanJob(rows)
			if err != nil {
				return domain.JobRecord{}, 0, err
			}
			return *j, j.ID, nil
		})
}

// ListOperatorVisible 查询运维列表中需要展示的作业记录。
func (r *JobRepo) ListOperatorVisible(ctx context.Context, q store.Querier,
	p domain.PageParams) ([]domain.JobRecord, int64, error) {
	return listPage[domain.JobRecord](ctx, q,
		`SELECT `+jobCols+` FROM job_record
		 WHERE id > ? AND NOT (status = 'failed' AND attempts < max_attempts)
		 ORDER BY id ASC LIMIT ?`,
		[]any{p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.JobRecord, int64, error) {
			j, err := scanJob(rows)
			if err != nil {
				return domain.JobRecord{}, 0, err
			}
			return *j, j.ID, nil
		})
}
