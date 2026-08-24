package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// TestRepo 压力试验仓储。
type TestRepo struct{}

// NewTestRepo 创建试验仓储。
func NewTestRepo() *TestRepo { return &TestRepo{} }

const testCols = `id, round_id, plan_id, stage_no, stage_name, target_pressure_mpa, status, started_at, sealed_at, version`

func scanTest(row interface{ Scan(...any) error }) (*domain.PressureTest, error) {
	var t domain.PressureTest
	var started string
	var sealed sql.NullString
	err := row.Scan(&t.ID, &t.RoundID, &t.PlanID, &t.StageNo, &t.StageName, &t.TargetPressure,
		&t.Status, &started, &sealed, &t.Version)
	if err != nil {
		return nil, err
	}
	t.StartedAt = strToTime(started)
	t.SealedAt = scanNullTime(sealed)
	return &t, nil
}

// Create 启动试验。
func (r *TestRepo) Create(ctx context.Context, q store.Querier, t *domain.PressureTest) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO pressure_test(round_id, plan_id, stage_no, stage_name, target_pressure_mpa, status, started_at, version)
		 VALUES(?,?,?,?,?,?,?,1)`,
		t.RoundID, t.PlanID, t.StageNo, t.StageName, t.TargetPressure, string(t.Status), timeToStr(t.StartedAt))
	if err != nil {
		return err
	}
	t.ID, _ = res.LastInsertId()
	t.Version = 1
	return nil
}

// GetByID 按 ID 查询试验。
func (r *TestRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.PressureTest, error) {
	var out *domain.PressureTest
	err := getOne(ctx, q, "压力试验", id,
		`SELECT `+testCols+` FROM pressure_test WHERE id = ?`,
		func(row *sql.Row) error {
			t, err := scanTest(row)
			if err != nil {
				return err
			}
			out = t
			return nil
		})
	return out, err
}

// ListByRound 轮次内试验列表。
func (r *TestRepo) ListByRound(ctx context.Context, q store.Querier, roundID int64) ([]domain.PressureTest, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+testCols+` FROM pressure_test WHERE round_id = ? ORDER BY stage_no ASC`, roundID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PressureTest
	for rows.Next() {
		t, err := scanTest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// ListByPlan 计划关联试验列表。
func (r *TestRepo) ListByPlan(ctx context.Context, q store.Querier, planID int64) ([]domain.PressureTest, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+testCols+` FROM pressure_test WHERE plan_id = ? ORDER BY stage_no ASC`, planID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PressureTest
	for rows.Next() {
		t, err := scanTest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

// Seal 封存试验（乐观锁）。
func (r *TestRepo) Seal(ctx context.Context, q store.Querier, id, version int64, status domain.TestStatus, sealedAt string) error {
	return execOptimistic(ctx, q,
		`UPDATE pressure_test SET status=?, sealed_at=?, version=version+1 WHERE id=? AND version=? AND status='collecting'`,
		string(status), sealedAt, id, version)
}

// ReadingRepo 压力读数仓储。
type ReadingRepo struct{}

// NewReadingRepo 创建读数仓储。
func NewReadingRepo() *ReadingRepo { return &ReadingRepo{} }

const readingCols = `id, test_id, round_id, sensor_id, stage_no, pressure_mpa, measured_at, seq, received_at, is_late, created_at`

func scanReading(row interface{ Scan(...any) error }) (*domain.PressureReading, error) {
	var rd domain.PressureReading
	var measured, received, created string
	var isLate int
	err := row.Scan(&rd.ID, &rd.TestID, &rd.RoundID, &rd.SensorID, &rd.StageNo, &rd.PressureMPa,
		&measured, &rd.Seq, &received, &isLate, &created)
	if err != nil {
		return nil, err
	}
	rd.MeasuredAt, rd.ReceivedAt, rd.CreatedAt = strToTime(measured), strToTime(received), strToTime(created)
	rd.IsLate = isLate == 1
	return &rd, nil
}

// Insert 写入单条读数；唯一键冲突返回 false（幂等去重）。
func (r *ReadingRepo) Insert(ctx context.Context, q store.Querier, rd *domain.PressureReading) (bool, error) {
	res, err := q.ExecContext(ctx,
		`INSERT INTO pressure_reading(test_id, round_id, sensor_id, stage_no, pressure_mpa, measured_at, seq, received_at, is_late, created_at)
		 VALUES(?,?,?,?,?,?,?,?,?,?)
		 ON CONFLICT(test_id, sensor_id, stage_no, measured_at) DO NOTHING`,
		rd.TestID, rd.RoundID, rd.SensorID, rd.StageNo, rd.PressureMPa,
		timeToStr(rd.MeasuredAt), rd.Seq, timeToStr(rd.ReceivedAt), boolToInt(rd.IsLate), timeToStr(rd.CreatedAt))
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n == 1 {
		rd.ID, _ = res.LastInsertId()
		return true, nil
	}
	return false, nil
}

// ListByTest 试验读数（按阶段与时间升序）。
func (r *ReadingRepo) ListByTest(ctx context.Context, q store.Querier, testID int64) ([]domain.PressureReading, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+readingCols+` FROM pressure_reading WHERE test_id = ? ORDER BY sensor_id ASC, stage_no ASC, measured_at ASC, seq ASC`, testID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PressureReading
	for rows.Next() {
		rd, err := scanReading(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rd)
	}
	return out, rows.Err()
}

// PageByTest 试验读数稳定分页。
func (r *ReadingRepo) PageByTest(ctx context.Context, q store.Querier, testID int64, p domain.PageParams) ([]domain.PressureReading, int64, error) {
	return listPage[domain.PressureReading](ctx, q,
		`SELECT `+readingCols+` FROM pressure_reading WHERE test_id = ? AND id > ? ORDER BY id ASC LIMIT ?`,
		[]any{testID, p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.PressureReading, int64, error) {
			rd, err := scanReading(rows)
			if err != nil {
				return domain.PressureReading{}, 0, err
			}
			return *rd, rd.ID, nil
		})
}

// MaxSeq 当前试验最大序号。
func (r *ReadingRepo) MaxSeq(ctx context.Context, q store.Querier, testID int64) (int64, error) {
	var n sql.NullInt64
	err := q.QueryRowContext(ctx, `SELECT MAX(seq) FROM pressure_reading WHERE test_id = ?`, testID).Scan(&n)
	if err != nil {
		return 0, err
	}
	return n.Int64, nil
}

// TrendByWellbore 井筒时间窗内全部读数（压力趋势查询）。
// 趋势需完整展示时间窗内的历史读数，包括试验封存后补传的迟到读数
// （is_late=true，携带真实测量时间）。is_late 只影响重评估与许可，
// 不影响趋势展示，故此处不做 is_late 过滤。
func (r *ReadingRepo) TrendByWellbore(ctx context.Context, q store.Querier, wellboreID int64, from, to string) ([]domain.PressureReading, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+readingCols+` FROM pressure_reading WHERE sensor_id IN
		   (SELECT id FROM pressure_sensor WHERE wellbore_id = ?)
		 AND measured_at >= ? AND measured_at <= ?
		 ORDER BY measured_at ASC, id ASC`,
		wellboreID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.PressureReading
	for rows.Next() {
		rd, err := scanReading(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rd)
	}
	return out, rows.Err()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
