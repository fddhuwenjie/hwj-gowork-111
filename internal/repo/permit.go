package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// PermitRepo 注采许可仓储。
type PermitRepo struct{}

// NewPermitRepo 创建许可仓储。
func NewPermitRepo() *PermitRepo { return &PermitRepo{} }

const permitCols = `id, permit_no, plan_id, wellbore_id, kind, issued_at, valid_from, valid_to, status, rule_version_id, snapshot_id, reviewer, version, created_at`

func scanPermit(row interface{ Scan(...any) error }) (*domain.Permit, error) {
	var p domain.Permit
	var issued, from, to, created string
	err := row.Scan(&p.ID, &p.PermitNo, &p.PlanID, &p.WellboreID, &p.Kind, &issued, &from, &to,
		&p.Status, &p.RuleVersionID, &p.SnapshotID, &p.Reviewer, &p.Version, &created)
	if err != nil {
		return nil, err
	}
	p.IssuedAt, p.ValidFrom, p.ValidTo, p.CreatedAt = strToTime(issued), strToTime(from), strToTime(to), strToTime(created)
	return &p, nil
}

// Create 签发许可。
func (r *PermitRepo) Create(ctx context.Context, q store.Querier, p *domain.Permit) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO permit(permit_no, plan_id, wellbore_id, kind, issued_at, valid_from, valid_to, status, rule_version_id, snapshot_id, reviewer, version, created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,1,?)`,
		p.PermitNo, p.PlanID, p.WellboreID, string(p.Kind), timeToStr(p.IssuedAt),
		timeToStr(p.ValidFrom), timeToStr(p.ValidTo), string(p.Status),
		p.RuleVersionID, p.SnapshotID, p.Reviewer, timeToStr(p.CreatedAt))
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	p.Version = 1
	return nil
}

// GetByID 按 ID 查询许可。
func (r *PermitRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Permit, error) {
	var out *domain.Permit
	err := getOne(ctx, q, "注采许可", id,
		`SELECT `+permitCols+` FROM permit WHERE id = ?`,
		func(row *sql.Row) error {
			p, err := scanPermit(row)
			if err != nil {
				return err
			}
			out = p
			return nil
		})
	return out, err
}

// GetByPlan 按计划查询许可。
func (r *PermitRepo) GetByPlan(ctx context.Context, q store.Querier, planID int64) (*domain.Permit, error) {
	row := q.QueryRowContext(ctx, `SELECT `+permitCols+` FROM permit WHERE plan_id = ?`, planID)
	p, err := scanPermit(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return p, nil
}

// List 许可分页。
func (r *PermitRepo) List(ctx context.Context, q store.Querier, wellboreID int64, p domain.PageParams) ([]domain.Permit, int64, error) {
	query := `SELECT ` + permitCols + ` FROM permit WHERE id > ?`
	args := []any{p.Cursor}
	if wellboreID > 0 {
		query += ` AND wellbore_id = ?`
		args = append(args, wellboreID)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, p.Limit+1)
	return listPage[domain.Permit](ctx, q, query, args, p.Limit,
		func(rows *sql.Rows) (domain.Permit, int64, error) {
			pm, err := scanPermit(rows)
			if err != nil {
				return domain.Permit{}, 0, err
			}
			return *pm, pm.ID, nil
		})
}

// ListIssued 全部有效许可（临期/过期扫描用）。
func (r *PermitRepo) ListIssued(ctx context.Context, q store.Querier) ([]domain.Permit, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+permitCols+` FROM permit WHERE status = 'issued' ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Permit
	for rows.Next() {
		p, err := scanPermit(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// MarkExpired 许可过期。
func (r *PermitRepo) MarkExpired(ctx context.Context, q store.Querier, id int64) error {
	_, err := q.ExecContext(ctx,
		`UPDATE permit SET status='expired', version=version+1 WHERE id=? AND status='issued'`, id)
	return err
}

// Revoke 撤销许可（乐观锁）。
func (r *PermitRepo) Revoke(ctx context.Context, q store.Querier, id, version int64) error {
	return execOptimistic(ctx, q,
		`UPDATE permit SET status='revoked', version=version+1 WHERE id=? AND version=? AND status='issued'`, id, version)
}

// IdemRepo 幂等键仓储。
type IdemRepo struct{}

// NewIdemRepo 创建幂等键仓储。
func NewIdemRepo() *IdemRepo { return &IdemRepo{} }

// IdemRecord 幂等记录。
type IdemRecord struct {
	Key          string
	StatusCode   int
	ResponseBody string
}

// Get 查询幂等记录。
func (r *IdemRepo) Get(ctx context.Context, q store.Querier, key, method, path string) (*IdemRecord, error) {
	row := q.QueryRowContext(ctx,
		`SELECT key, status_code, response_body FROM idempotency_key WHERE key = ? AND method = ? AND path = ?`,
		key, method, path)
	var rec IdemRecord
	if err := row.Scan(&rec.Key, &rec.StatusCode, &rec.ResponseBody); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return &rec, nil
}

// Save 保存幂等记录；冲突（并发重复）时返回已存在。
func (r *IdemRepo) Save(ctx context.Context, q store.Querier, key, method, path string, statusCode int, body, now string) error {
	_, err := q.ExecContext(ctx,
		`INSERT INTO idempotency_key(key, method, path, status_code, response_body, created_at) VALUES(?,?,?,?,?,?)
		 ON CONFLICT(key) DO NOTHING`,
		key, method, path, statusCode, body, now)
	return err
}

// CreateDetached writes a prepared permit without its originating transaction.
func (r *PermitRepo) CreateDetached(ctx context.Context, q store.Querier, p *domain.Permit) error {
	p.ID = 0
	p.Version = 0
	return r.Create(ctx, q, p)
}
