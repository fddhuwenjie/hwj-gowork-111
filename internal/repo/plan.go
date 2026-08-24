package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// PlanRepo 计划仓储。
type PlanRepo struct{}

// NewPlanRepo 创建计划仓储。
func NewPlanRepo() *PlanRepo { return &PlanRepo{} }

const planCols = `id, plan_no, wellbore_id, kind, target_pressure_mpa, planned_start, planned_end, status,
rule_version_id, frozen_risk_level, frozen_min_pressure_mpa, frozen_max_pressure_mpa, frozen_snapshot_id,
frozen_at, neighbor_check_result, version, created_at, updated_at`

func scanPlan(row interface{ Scan(...any) error }) (*domain.Plan, error) {
	var p domain.Plan
	var start, end, created, updated string
	var frozenAt sql.NullString
	err := row.Scan(&p.ID, &p.PlanNo, &p.WellboreID, &p.Kind, &p.TargetPressureMPa, &start, &end,
		&p.Status, &p.RuleVersionID, &p.FrozenRiskLevel, &p.FrozenMinPressure, &p.FrozenMaxPressure,
		&p.FrozenSnapshotID, &frozenAt, &p.NeighborCheckResult, &p.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	p.PlannedStart, p.PlannedEnd = strToTime(start), strToTime(end)
	p.CreatedAt, p.UpdatedAt = strToTime(created), strToTime(updated)
	p.FrozenAt = scanNullTime(frozenAt)
	return &p, nil
}

// Create 计划申报（含冻结字段）。
func (r *PlanRepo) Create(ctx context.Context, q store.Querier, p *domain.Plan) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO plan(plan_no, wellbore_id, kind, target_pressure_mpa, planned_start, planned_end, status,
		 rule_version_id, frozen_risk_level, frozen_min_pressure_mpa, frozen_max_pressure_mpa, frozen_snapshot_id, frozen_at, version, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,1,?,?)`,
		p.PlanNo, p.WellboreID, string(p.Kind), p.TargetPressureMPa,
		timeToStr(p.PlannedStart), timeToStr(p.PlannedEnd), string(p.Status),
		p.RuleVersionID, p.FrozenRiskLevel, p.FrozenMinPressure, p.FrozenMaxPressure,
		p.FrozenSnapshotID, nullTimeToStr(p.FrozenAt), timeToStr(p.CreatedAt), timeToStr(p.UpdatedAt))
	if err != nil {
		return err
	}
	p.ID, _ = res.LastInsertId()
	p.Version = 1
	return nil
}

// GetByID 按 ID 查询计划。
func (r *PlanRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Plan, error) {
	var out *domain.Plan
	err := getOne(ctx, q, "计划", id,
		`SELECT `+planCols+` FROM plan WHERE id = ?`,
		func(row *sql.Row) error {
			p, err := scanPlan(row)
			if err != nil {
				return err
			}
			out = p
			return nil
		})
	return out, err
}

// List 计划分页（可按井筒过滤）。
func (r *PlanRepo) List(ctx context.Context, q store.Querier, wellboreID int64, p domain.PageParams) ([]domain.Plan, int64, error) {
	query := `SELECT ` + planCols + ` FROM plan WHERE id > ?`
	args := []any{p.Cursor}
	if wellboreID > 0 {
		query += ` AND wellbore_id = ?`
		args = append(args, wellboreID)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, p.Limit+1)
	return listPage[domain.Plan](ctx, q, query, args, p.Limit,
		func(rows *sql.Rows) (domain.Plan, int64, error) {
			pl, err := scanPlan(rows)
			if err != nil {
				return domain.Plan{}, 0, err
			}
			return *pl, pl.ID, nil
		})
}

// ListActiveByWellbore 查询井筒处于在途状态的计划（冲突校核用）。
func (r *PlanRepo) ListActiveByWellbore(ctx context.Context, q store.Querier, wellboreID int64) ([]domain.Plan, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+planCols+` FROM plan WHERE wellbore_id = ? AND status IN ('submitted','neighbor_checked','isolated','testing','tested','reviewing','permitted') ORDER BY id ASC`,
		wellboreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// TransitStatus 计划状态迁移（乐观锁）。
func (r *PlanRepo) TransitStatus(ctx context.Context, q store.Querier, id, version int64, to domain.PlanStatus, now string) error {
	return execOptimistic(ctx, q,
		`UPDATE plan SET status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(to), now, id, version)
}


// TransitStatusUnchecked advances a plan without an optimistic version guard.
func (r *PlanRepo) TransitStatusUnchecked(ctx context.Context, q store.Querier, id int64, to domain.PlanStatus, now string) error {
	return execOptimistic(ctx, q,
		`UPDATE plan SET status=?, version=version+1, updated_at=? WHERE id=?`,
		string(to), now, id)
}

// SaveNeighborCheck 保存相邻井校核结果并迁移状态（乐观锁）。
func (r *PlanRepo) SaveNeighborCheck(ctx context.Context, q store.Querier, id, version int64,
	result string, to domain.PlanStatus, now string) error {
	return execOptimistic(ctx, q,
		`UPDATE plan SET status=?, neighbor_check_result=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(to), result, now, id, version)
}

// IsolationRepo 隔离措施仓储。
type IsolationRepo struct{}

// NewIsolationRepo 创建隔离仓储。
func NewIsolationRepo() *IsolationRepo { return &IsolationRepo{} }

const isolationCols = `id, plan_id, wellbore_id, measure_type, applied_by, applied_at, status, released_at, released_by, version, created_at`

func scanIsolation(row interface{ Scan(...any) error }) (*domain.Isolation, error) {
	var iso domain.Isolation
	var applied, created string
	var releasedAt sql.NullString
	err := row.Scan(&iso.ID, &iso.PlanID, &iso.WellboreID, &iso.MeasureType, &iso.AppliedBy,
		&applied, &iso.Status, &releasedAt, &iso.ReleasedBy, &iso.Version, &created)
	if err != nil {
		return nil, err
	}
	iso.AppliedAt, iso.CreatedAt = strToTime(applied), strToTime(created)
	iso.ReleasedAt = scanNullTime(releasedAt)
	return &iso, nil
}

// Create 登记隔离措施。
func (r *IsolationRepo) Create(ctx context.Context, q store.Querier, iso *domain.Isolation) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO isolation(plan_id, wellbore_id, measure_type, applied_by, applied_at, status, version, created_at)
		 VALUES(?,?,?,?,?,?,1,?)`,
		iso.PlanID, iso.WellboreID, iso.MeasureType, iso.AppliedBy, timeToStr(iso.AppliedAt),
		string(iso.Status), timeToStr(iso.CreatedAt))
	if err != nil {
		return err
	}
	iso.ID, _ = res.LastInsertId()
	iso.Version = 1
	return nil
}

// GetByID 按 ID 查询隔离。
func (r *IsolationRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Isolation, error) {
	var out *domain.Isolation
	err := getOne(ctx, q, "隔离措施", id,
		`SELECT `+isolationCols+` FROM isolation WHERE id = ?`,
		func(row *sql.Row) error {
			iso, err := scanIsolation(row)
			if err != nil {
				return err
			}
			out = iso
			return nil
		})
	return out, err
}

// ActiveByPlan 查询计划在役隔离。
func (r *IsolationRepo) ActiveByPlan(ctx context.Context, q store.Querier, planID int64) (*domain.Isolation, error) {
	row := q.QueryRowContext(ctx,
		`SELECT `+isolationCols+` FROM isolation WHERE plan_id = ? AND status = 'active' ORDER BY id DESC LIMIT 1`, planID)
	iso, err := scanIsolation(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return iso, nil
}

// Release 解除隔离（乐观锁）。
func (r *IsolationRepo) Release(ctx context.Context, q store.Querier, id, version int64, releasedAt, releasedBy string) error {
	return execOptimistic(ctx, q,
		`UPDATE isolation SET status='released', released_at=?, released_by=?, version=version+1 WHERE id=? AND version=? AND status='active'`,
		releasedAt, releasedBy, id, version)
}
