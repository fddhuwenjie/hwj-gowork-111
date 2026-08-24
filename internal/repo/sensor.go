package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// SensorRepo 传感器仓储。
type SensorRepo struct{}

// NewSensorRepo 创建传感器仓储。
func NewSensorRepo() *SensorRepo { return &SensorRepo{} }

const sensorCols = `id, wellbore_id, code, position, range_min_mpa, range_max_mpa, accuracy_pct,
calibrated_at, calibration_valid_days, calib_min_mpa, calib_max_mpa, status, version, created_at, updated_at`

func scanSensor(row interface{ Scan(...any) error }) (*domain.Sensor, error) {
	var s domain.Sensor
	var created, updated string
	var calibratedAt sql.NullString
	err := row.Scan(&s.ID, &s.WellboreID, &s.Code, &s.Position, &s.RangeMinMPa, &s.RangeMaxMPa,
		&s.AccuracyPct, &calibratedAt, &s.CalibrationValidDays, &s.CalibMinMPa, &s.CalibMaxMPa,
		&s.Status, &s.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	s.CalibratedAt = scanNullTime(calibratedAt)
	s.CreatedAt, s.UpdatedAt = strToTime(created), strToTime(updated)
	return &s, nil
}

// Create 传感器登记。
func (r *SensorRepo) Create(ctx context.Context, q store.Querier, s *domain.Sensor) error {
	now := timeToStr(s.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO pressure_sensor(wellbore_id, code, position, range_min_mpa, range_max_mpa, accuracy_pct, status, version, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,1,?,?)`,
		s.WellboreID, s.Code, s.Position, s.RangeMinMPa, s.RangeMaxMPa, s.AccuracyPct, string(s.Status), now, now)
	if err != nil {
		return err
	}
	s.ID, _ = res.LastInsertId()
	s.Version = 1
	return nil
}

// GetByID 按 ID 查询传感器。
func (r *SensorRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Sensor, error) {
	var out *domain.Sensor
	err := getOne(ctx, q, "传感器", id,
		`SELECT `+sensorCols+` FROM pressure_sensor WHERE id = ?`,
		func(row *sql.Row) error {
			s, err := scanSensor(row)
			if err != nil {
				return err
			}
			out = s
			return nil
		})
	return out, err
}

// GetByCode 按编码查询传感器。
func (r *SensorRepo) GetByCode(ctx context.Context, q store.Querier, code string) (*domain.Sensor, error) {
	row := q.QueryRowContext(ctx, `SELECT `+sensorCols+` FROM pressure_sensor WHERE code = ? AND status != 'disabled'`, code)
	s, err := scanSensor(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, domain.NotFound("传感器编码 %s 不存在", code)
		}
		return nil, err
	}
	return s, nil
}

// ListByWellbore 井筒传感器列表。
func (r *SensorRepo) ListByWellbore(ctx context.Context, q store.Querier, wellboreID int64) ([]domain.Sensor, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+sensorCols+` FROM pressure_sensor WHERE wellbore_id = ?
 ORDER BY id ASC`, wellboreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Sensor
	for rows.Next() {
		s, err := scanSensor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// List 传感器分页。
func (r *SensorRepo) List(ctx context.Context, q store.Querier, p domain.PageParams) ([]domain.Sensor, int64, error) {
	return listPage[domain.Sensor](ctx, q,
		`SELECT `+sensorCols+` FROM pressure_sensor WHERE id > ? ORDER BY id ASC LIMIT ?`,
		[]any{p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.Sensor, int64, error) {
			s, err := scanSensor(rows)
			if err != nil {
				return domain.Sensor{}, 0, err
			}
			return *s, s.ID, nil
		})
}

// ListActive 全部在役传感器（后台扫描用）。
func (r *SensorRepo) ListActive(ctx context.Context, q store.Querier) ([]domain.Sensor, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+sensorCols+` FROM pressure_sensor WHERE status = 'active' ORDER BY id ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Sensor
	for rows.Next() {
		s, err := scanSensor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

// SaveCalibration 写入学准结果（乐观锁）。
func (r *SensorRepo) SaveCalibration(ctx context.Context, q store.Querier, s *domain.Sensor) error {
	return execOptimistic(ctx, q,
		`UPDATE pressure_sensor SET calibrated_at=?, calibration_valid_days=?, calib_min_mpa=?, calib_max_mpa=?, status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		nullTimeToStr(s.CalibratedAt), s.CalibrationValidDays, s.CalibMinMPa, s.CalibMaxMPa,
		string(s.Status), timeToStr(s.UpdatedAt), s.ID, s.Version)
}

// MarkExpired 标记校准过期。
func (r *SensorRepo) MarkExpired(ctx context.Context, q store.Querier, id int64, now string) error {
	_, err := q.ExecContext(ctx,
		`UPDATE pressure_sensor SET status='expired', version=version+1, updated_at=? WHERE id=? AND status='active'`, now, id)
	return err
}
