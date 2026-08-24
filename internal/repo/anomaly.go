package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// AnomalyRepo 异常事件仓储。
type AnomalyRepo struct{}

// NewAnomalyRepo 创建异常仓储。
func NewAnomalyRepo() *AnomalyRepo { return &AnomalyRepo{} }

const anomalyCols = `id, wellbore_id, round_id, test_id, sensor_id, anomaly_type, severity, status, description, detected_at, located_at, closed_at, version`

func scanAnomaly(row interface{ Scan(...any) error }) (*domain.Anomaly, error) {
	var a domain.Anomaly
	var detected string
	var located, closed sql.NullString
	err := row.Scan(&a.ID, &a.WellboreID, &a.RoundID, &a.TestID, &a.SensorID, &a.AnomalyType,
		&a.Severity, &a.Status, &a.Description, &detected, &located, &closed, &a.Version)
	if err != nil {
		return nil, err
	}
	a.DetectedAt = strToTime(detected)
	a.LocatedAt = scanNullTime(located)
	a.ClosedAt = scanNullTime(closed)
	return &a, nil
}

// Create 登记异常。
func (r *AnomalyRepo) Create(ctx context.Context, q store.Querier, a *domain.Anomaly) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO anomaly(wellbore_id, round_id, test_id, sensor_id, anomaly_type, severity, status, description, detected_at, version)
		 VALUES(?,?,?,?,?,?,?,?,?,1)`,
		a.WellboreID, a.RoundID, a.TestID, a.SensorID, string(a.AnomalyType), string(a.Severity),
		string(a.Status), a.Description, timeToStr(a.DetectedAt))
	if err != nil {
		return err
	}
	a.ID, _ = res.LastInsertId()
	a.Version = 1
	return nil
}

// GetByID 按 ID 查询异常。
func (r *AnomalyRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Anomaly, error) {
	var out *domain.Anomaly
	err := getOne(ctx, q, "异常事件", id,
		`SELECT `+anomalyCols+` FROM anomaly WHERE id = ?`,
		func(row *sql.Row) error {
			a, err := scanAnomaly(row)
			if err != nil {
				return err
			}
			out = a
			return nil
		})
	return out, err
}

// List 异常分页（可按井筒/状态过滤）。
func (r *AnomalyRepo) List(ctx context.Context, q store.Querier, wellboreID int64, status string, p domain.PageParams) ([]domain.Anomaly, int64, error) {
	query := `SELECT ` + anomalyCols + ` FROM anomaly WHERE id > ?`
	args := []any{p.Cursor}
	if wellboreID > 0 {
		query += ` AND wellbore_id = ?`
		args = append(args, wellboreID)
	}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, p.Limit+1)
	return listPage[domain.Anomaly](ctx, q, query, args, p.Limit,
		func(rows *sql.Rows) (domain.Anomaly, int64, error) {
			a, err := scanAnomaly(rows)
			if err != nil {
				return domain.Anomaly{}, 0, err
			}
			return *a, a.ID, nil
		})
}

// ListOpenByWellbore 井筒未关闭异常。
func (r *AnomalyRepo) ListOpenByWellbore(ctx context.Context, q store.Querier, wellboreID int64) ([]domain.Anomaly, error) {
	activeStatuses := "'open','locating','located','repairing','retesting'"
	query := `SELECT `+anomalyCols+` FROM anomaly WHERE wellbore_id = ? AND status IN (` + activeStatuses + `) ORDER BY id ASC`
	rows, err := q.QueryContext(ctx, query, wellboreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Anomaly
	for rows.Next() {
		a, err := scanAnomaly(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

// TransitStatus 异常状态迁移（乐观锁）。
func (r *AnomalyRepo) TransitStatus(ctx context.Context, q store.Querier, id, version int64, to domain.AnomalyStatus, atCol, atVal string) error {
	query := `UPDATE anomaly SET status=?, version=version+1 WHERE id=? AND version=?`
	args := []any{string(to), id, version}
	if atCol != "" {
		query = `UPDATE anomaly SET status=?, ` + atCol + `=?, version=version+1 WHERE id=? AND version=?`
		args = []any{string(to), atVal, id, version}
	}
	return execOptimistic(ctx, q, query, args...)
}

// Escalate 升级严重度（后台超时用）。
func (r *AnomalyRepo) Escalate(ctx context.Context, q store.Querier, id int64, severity domain.AnomalySeverity) error {
	_, err := q.ExecContext(ctx,
		`UPDATE anomaly SET severity=?, version=version+1 WHERE id=? AND status != 'closed'`, string(severity), id)
	return err
}

// RepairRepo 维修作业仓储。
type RepairRepo struct{}

// NewRepairRepo 创建维修仓储。
func NewRepairRepo() *RepairRepo { return &RepairRepo{} }

const repairCols = `id, anomaly_id, wellbore_id, content, crew, status, started_at, deadline, finished_at, closed_at, retest_round_id, retest_test_id, version`

func scanRepair(row interface{ Scan(...any) error }) (*domain.Repair, error) {
	var r domain.Repair
	var started, deadline string
	var finished, closed sql.NullString
	err := row.Scan(&r.ID, &r.AnomalyID, &r.WellboreID, &r.Content, &r.Crew, &r.Status,
		&started, &deadline, &finished, &closed, &r.RetestRoundID, &r.RetestTestID, &r.Version)
	if err != nil {
		return nil, err
	}
	r.StartedAt, r.Deadline = strToTime(started), strToTime(deadline)
	r.FinishedAt = scanNullTime(finished)
	r.ClosedAt = scanNullTime(closed)
	return &r, nil
}

// Create 创建维修作业。
func (r *RepairRepo) Create(ctx context.Context, q store.Querier, rp *domain.Repair) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO repair(anomaly_id, wellbore_id, content, crew, status, started_at, deadline, version)
		 VALUES(?,?,?,?,?,?,?,1)`,
		rp.AnomalyID, rp.WellboreID, rp.Content, rp.Crew, string(rp.Status),
		timeToStr(rp.StartedAt), timeToStr(rp.Deadline))
	if err != nil {
		return err
	}
	rp.ID, _ = res.LastInsertId()
	rp.Version = 1
	return nil
}

// GetByID 按 ID 查询维修。
func (r *RepairRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Repair, error) {
	var out *domain.Repair
	err := getOne(ctx, q, "维修作业", id,
		`SELECT `+repairCols+` FROM repair WHERE id = ?`,
		func(row *sql.Row) error {
			rp, err := scanRepair(row)
			if err != nil {
				return err
			}
			out = rp
			return nil
		})
	return out, err
}

// List 维修分页。
func (r *RepairRepo) List(ctx context.Context, q store.Querier, wellboreID int64, p domain.PageParams) ([]domain.Repair, int64, error) {
	query := `SELECT ` + repairCols + ` FROM repair WHERE id > ?`
	args := []any{p.Cursor}
	if wellboreID > 0 {
		query += ` AND wellbore_id = ?`
		args = append(args, wellboreID)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, p.Limit+1)
	return listPage[domain.Repair](ctx, q, query, args, p.Limit,
		func(rows *sql.Rows) (domain.Repair, int64, error) {
			rp, err := scanRepair(rows)
			if err != nil {
				return domain.Repair{}, 0, err
			}
			return *rp, rp.ID, nil
		})
}

// Finish 完工登记（乐观锁）。
func (r *RepairRepo) Finish(ctx context.Context, q store.Querier, id, version int64, finishedAt string) error {
	return execOptimistic(ctx, q,
		`UPDATE repair SET status='done', finished_at=?, version=version+1 WHERE id=? AND version=? AND status='in_progress'`,
		finishedAt, id, version)
}

// Close 关闭维修并记录复测关联（乐观锁）。
func (r *RepairRepo) Close(ctx context.Context, q store.Querier, id, version int64, closedAt string, retestRoundID, retestTestID int64) error {
	return execOptimistic(ctx, q,
		`UPDATE repair SET status='closed', closed_at=?, retest_round_id=?, retest_test_id=?, version=version+1 WHERE id=? AND version=? AND status IN ('done','overdue')`,
		closedAt, retestRoundID, retestTestID, id, version)
}

// MarkOverdue 标记超时。
func (r *RepairRepo) MarkOverdue(ctx context.Context, q store.Querier, id int64) error {
	_, err := q.ExecContext(ctx,
		`UPDATE repair SET status='overdue', version=version+1 WHERE id=? AND status IN ('in_progress','done')`, id)
	return err
}

// ListTimeoutCandidates 查询可能超时的维修。
func (r *RepairRepo) ListTimeoutCandidates(ctx context.Context, q store.Querier, now string) ([]domain.Repair, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+repairCols+` FROM repair WHERE status IN ('in_progress','done') AND deadline < ? ORDER BY id ASC`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Repair
	for rows.Next() {
		rp, err := scanRepair(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rp)
	}
	return out, rows.Err()
}
