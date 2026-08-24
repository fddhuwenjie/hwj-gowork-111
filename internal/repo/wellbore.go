package repo

import (
	"context"
	"database/sql"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// WellboreRepo 井筒仓储。
type WellboreRepo struct{}

// NewWellboreRepo 创建井筒仓储。
func NewWellboreRepo() *WellboreRepo { return &WellboreRepo{} }

const wellboreCols = `id, group_id, code, name, well_type, risk_level, depth_m, status, version, created_at, updated_at`

func scanWellbore(row interface{ Scan(...any) error }) (*domain.Wellbore, error) {
	var w domain.Wellbore
	var created, updated string
	err := row.Scan(&w.ID, &w.GroupID, &w.Code, &w.Name, &w.WellType, &w.RiskLevel,
		&w.DepthM, &w.Status, &w.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	w.CreatedAt, w.UpdatedAt = strToTime(created), strToTime(updated)
	return &w, nil
}

// Create 井筒登记。
func (r *WellboreRepo) Create(ctx context.Context, q store.Querier, w *domain.Wellbore) error {
	now := timeToStr(w.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO wellbore(group_id, code, name, well_type, risk_level, depth_m, status, version, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,1,?,?)`,
		w.GroupID, w.Code, w.Name, string(w.WellType), string(w.RiskLevel), w.DepthM, string(w.Status), now, now)
	if err != nil {
		return err
	}
	w.ID, _ = res.LastInsertId()
	w.Version = 1
	return nil
}

// GetByID 按 ID 查询井筒。
func (r *WellboreRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Wellbore, error) {
	var out *domain.Wellbore
	err := getOne(ctx, q, "井筒", id,
		`SELECT `+wellboreCols+` FROM wellbore WHERE id = ?`,
		func(row *sql.Row) error {
			w, err := scanWellbore(row)
			if err != nil {
				return err
			}
			out = w
			return nil
		})
	return out, err
}

// List 井筒分页（可按井组过滤）。
func (r *WellboreRepo) List(ctx context.Context, q store.Querier, groupID int64, p domain.PageParams) ([]domain.Wellbore, int64, error) {
	query := `SELECT ` + wellboreCols + ` FROM wellbore WHERE id > ?`
	args := []any{p.Cursor}
	if groupID > 0 {
		query += ` AND group_id = ?`
		args = append(args, groupID)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, p.Limit+1)
	return listPage[domain.Wellbore](ctx, q, query, args, p.Limit,
		func(rows *sql.Rows) (domain.Wellbore, int64, error) {
			w, err := scanWellbore(rows)
			if err != nil {
				return domain.Wellbore{}, 0, err
			}
			return *w, w.ID, nil
		})
}

// ListByGroup 查询井组全部井筒（不分页，内部使用）。
func (r *WellboreRepo) ListByGroup(ctx context.Context, q store.Querier, groupID int64) ([]domain.Wellbore, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+wellboreCols+` FROM wellbore WHERE group_id = ? ORDER BY id ASC`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Wellbore
	for rows.Next() {
		w, err := scanWellbore(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *w)
	}
	return out, rows.Err()
}

// UpdateStatus 井筒状态迁移（乐观锁）。
func (r *WellboreRepo) UpdateStatus(ctx context.Context, q store.Querier, id int64, fromVersion int64,
	status domain.WellboreStatus, now string) error {
	return execOptimistic(ctx, q,
		`UPDATE wellbore SET status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(status), now, id, fromVersion)
}

// UpdateRisk 更新风险等级（乐观锁）。
func (r *WellboreRepo) UpdateRisk(ctx context.Context, q store.Querier, id int64, fromVersion int64,
	risk domain.RiskLevel, now string) error {
	return execOptimistic(ctx, q,
		`UPDATE wellbore SET risk_level=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		string(risk), now, id, fromVersion)
}

// CasingRepo 套管层仓储。
type CasingRepo struct{}

// NewCasingRepo 创建套管层仓储。
func NewCasingRepo() *CasingRepo { return &CasingRepo{} }

const casingCols = `id, wellbore_id, layer_no, layer_name, outer_diameter_mm, wall_thickness_mm, top_depth_m, bottom_depth_m, material, version, created_at, updated_at`

func scanCasing(row interface{ Scan(...any) error }) (*domain.CasingLayer, error) {
	var c domain.CasingLayer
	var created, updated string
	err := row.Scan(&c.ID, &c.WellboreID, &c.LayerNo, &c.LayerName, &c.OuterDiameterMM,
		&c.WallThicknessMM, &c.TopDepthM, &c.BottomDepthM, &c.Material, &c.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	c.CreatedAt, c.UpdatedAt = strToTime(created), strToTime(updated)
	return &c, nil
}

// Create 套管层登记。
func (r *CasingRepo) Create(ctx context.Context, q store.Querier, c *domain.CasingLayer) error {
	now := timeToStr(c.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO casing_layer(wellbore_id, layer_no, layer_name, outer_diameter_mm, wall_thickness_mm, top_depth_m, bottom_depth_m, material, version, created_at, updated_at)
		 VALUES(?,?,?,?,?,?,?,?,1,?,?)`,
		c.WellboreID, c.LayerNo, c.LayerName, c.OuterDiameterMM, c.WallThicknessMM,
		c.TopDepthM, c.BottomDepthM, c.Material, now, now)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	c.Version = 1
	return nil
}

// ListByWellbore 井筒套管层列表。
func (r *CasingRepo) ListByWellbore(ctx context.Context, q store.Querier, wellboreID int64) ([]domain.CasingLayer, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+casingCols+` FROM casing_layer WHERE wellbore_id = ? ORDER BY layer_no ASC`, wellboreID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.CasingLayer
	for rows.Next() {
		c, err := scanCasing(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}
