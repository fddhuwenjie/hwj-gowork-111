package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// CorrosionRepo 腐蚀检测仓储。
type CorrosionRepo struct{}

// NewCorrosionRepo 创建腐蚀检测仓储。
func NewCorrosionRepo() *CorrosionRepo { return &CorrosionRepo{} }

const corrosionCols = `id, wellbore_id, round_id, method, max_wall_loss_pct, conclusion, inspected_at, report_no, version, created_at`

func scanCorrosion(row interface{ Scan(...any) error }) (*domain.CorrosionInspection, error) {
	var c domain.CorrosionInspection
	var inspected, created string
	err := row.Scan(&c.ID, &c.WellboreID, &c.RoundID, &c.Method, &c.MaxWallLossPct,
		&c.Conclusion, &inspected, &c.ReportNo, &c.Version, &created)
	if err != nil {
		return nil, err
	}
	c.InspectedAt, c.CreatedAt = strToTime(inspected), strToTime(created)
	return &c, nil
}

// Create 腐蚀检测登记。
func (r *CorrosionRepo) Create(ctx context.Context, q store.Querier, c *domain.CorrosionInspection) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO corrosion_inspection(wellbore_id, round_id, method, max_wall_loss_pct, conclusion, inspected_at, report_no, version, created_at)
		 VALUES(?,?,?,?,?,?,?,1,?)`,
		c.WellboreID, c.RoundID, c.Method, c.MaxWallLossPct, string(c.Conclusion),
		timeToStr(c.InspectedAt), c.ReportNo, timeToStr(c.CreatedAt))
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	c.Version = 1
	return nil
}

// ListByWellbore 井筒腐蚀检测分页。
func (r *CorrosionRepo) ListByWellbore(ctx context.Context, q store.Querier, wellboreID int64, p domain.PageParams) ([]domain.CorrosionInspection, int64, error) {
	return listPage[domain.CorrosionInspection](ctx, q,
		`SELECT `+corrosionCols+` FROM corrosion_inspection WHERE wellbore_id = ? AND id > ? ORDER BY id ASC LIMIT ?`,
		[]any{wellboreID, p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.CorrosionInspection, int64, error) {
			c, err := scanCorrosion(rows)
			if err != nil {
				return domain.CorrosionInspection{}, 0, err
			}
			return *c, c.ID, nil
		})
}

// LatestByWellbore 最近一次腐蚀检测。
func (r *CorrosionRepo) LatestByWellbore(ctx context.Context, q store.Querier, wellboreID int64) (*domain.CorrosionInspection, error) {
	row := q.QueryRowContext(ctx,
		`SELECT `+corrosionCols+` FROM corrosion_inspection WHERE wellbore_id = ? ORDER BY id DESC LIMIT 1`, wellboreID)
	c, err := scanCorrosion(row)
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	return c, nil
}

// RuleRepo 完整性规则版本仓储。
type RuleRepo struct{}

// NewRuleRepo 创建规则版本仓储。
func NewRuleRepo() *RuleRepo { return &RuleRepo{} }

const ruleCols = `id, code, name, status, max_pressure_mpa, min_pressure_mpa, max_stage_deviation_mpa, max_wall_loss_pct, required_stages, reading_interval_sec, published_at, version, created_at, updated_at`

func scanRule(row interface{ Scan(...any) error }) (*domain.RuleVersion, error) {
	var r domain.RuleVersion
	var created, updated string
	var publishedAt sql.NullString
	err := row.Scan(&r.ID, &r.Code, &r.Name, &r.Status, &r.MaxPressureMPa, &r.MinPressureMPa,
		&r.MaxStageDeviation, &r.MaxWallLossPct, &r.RequiredStages, &r.ReadingIntervalSec,
		&publishedAt, &r.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	r.PublishedAt = scanNullTime(publishedAt)
	r.CreatedAt, r.UpdatedAt = strToTime(created), strToTime(updated)
	return &r, nil
}

// Create 创建规则版本（draft）。
func (r *RuleRepo) Create(ctx context.Context, q store.Querier, rv *domain.RuleVersion) error {
	now := timeToStr(rv.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO rule_version(code, name, status, max_pressure_mpa, min_pressure_mpa, max_stage_deviation_mpa, max_wall_loss_pct, required_stages, reading_interval_sec, version, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,?,1,?,?)`,
		rv.Code, rv.Name, string(rv.Status), rv.MaxPressureMPa, rv.MinPressureMPa,
		rv.MaxStageDeviation, rv.MaxWallLossPct, rv.RequiredStages, rv.ReadingIntervalSec, now, now)
	if err != nil {
		return err
	}
	rv.ID, _ = res.LastInsertId()
	rv.Version = 1
	return nil
}

// GetByID 按 ID 查询规则版本。
func (r *RuleRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.RuleVersion, error) {
	var out *domain.RuleVersion
	err := getOne(ctx, q, "规则版本", id,
		`SELECT `+ruleCols+` FROM rule_version WHERE id = ?`,
		func(row *sql.Row) error {
			r, err := scanRule(row)
			if err != nil {
				return err
			}
			out = r
			return nil
		})
	return out, err
}

// List 规则版本分页。
func (r *RuleRepo) List(ctx context.Context, q store.Querier, p domain.PageParams) ([]domain.RuleVersion, int64, error) {
	return listPage[domain.RuleVersion](ctx, q,
		`SELECT `+ruleCols+` FROM rule_version WHERE id > ? ORDER BY id ASC LIMIT ?`,
		[]any{p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.RuleVersion, int64, error) {
			rv, err := scanRule(rows)
			if err != nil {
				return domain.RuleVersion{}, 0, err
			}
			return *rv, rv.ID, nil
		})
}

// Publish 发布规则版本（乐观锁）。
func (r *RuleRepo) Publish(ctx context.Context, q store.Querier, id, version int64, publishedAt string) error {
	return execOptimistic(ctx, q,
		`UPDATE rule_version SET status='published', published_at=?, version=version+1, updated_at=? WHERE id=? AND version=? AND status='draft'`,
		publishedAt, publishedAt, id, version)
}

// LatestPublished returns the newest published rule, ignoring a plan's frozen version.
func (r *RuleRepo) LatestPublished(ctx context.Context, q store.Querier) (*domain.RuleVersion, error) {
	row := q.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM rule_version WHERE status = 'published' ORDER BY id DESC LIMIT 1`)
	rule, err := scanRule(row)
	if err != nil {
		return nil, err
	}
	return rule, nil
}
