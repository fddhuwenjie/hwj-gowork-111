package repo

import (
	"context"
	"database/sql"
	"time"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// SiteRepo 储气库仓储。
type SiteRepo struct{}

// NewSiteRepo 创建储气库仓储。
func NewSiteRepo() *SiteRepo { return &SiteRepo{} }

const siteCols = `id, code, name, region, status, version, created_at, updated_at`

func scanSite(row interface{ Scan(...any) error }) (*domain.Site, error) {
	var s domain.Site
	var created, updated string
	err := row.Scan(&s.ID, &s.Code, &s.Name, &s.Region, &s.Status, &s.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	s.CreatedAt, s.UpdatedAt = strToTime(created), strToTime(updated)
	return &s, nil
}

// Create 新建储气库。
func (r *SiteRepo) Create(ctx context.Context, q store.Querier, s *domain.Site) error {
	now := timeToStr(s.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO site(code, name, region, status, version, created_at, updated_at) VALUES(?,?,?,?,1,?,?)`,
		s.Code, s.Name, s.Region, string(s.Status), now, now)
	if err != nil {
		return err
	}
	s.ID, _ = res.LastInsertId()
	s.Version = 1
	return nil
}

// GetByID 按 ID 查询。
func (r *SiteRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.Site, error) {
	var out *domain.Site
	err := getOne(ctx, q, "储气库", id,
		`SELECT `+siteCols+` FROM site WHERE id = ?`,
		func(row *sql.Row) error {
			s, err := scanSite(row)
			if err != nil {
				return err
			}
			out = s
			return nil
		})
	return out, err
}

// List 稳定分页。
func (r *SiteRepo) List(ctx context.Context, q store.Querier, p domain.PageParams) ([]domain.Site, int64, error) {
	return listPage[domain.Site](ctx, q,
		`SELECT `+siteCols+` FROM site WHERE id > ? ORDER BY id ASC LIMIT ?`,
		[]any{p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.Site, int64, error) {
			s, err := scanSite(rows)
			if err != nil {
				return domain.Site{}, 0, err
			}
			return *s, s.ID, nil
		})
}

// Update 乐观锁更新。
func (r *SiteRepo) Update(ctx context.Context, q store.Querier, s *domain.Site) error {
	return execOptimistic(ctx, q,
		`UPDATE site SET name=?, region=?, status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		s.Name, s.Region, string(s.Status), timeToStr(time.Now().UTC()), s.ID, s.Version)
}

// GroupRepo 井组仓储。
type GroupRepo struct{}

// NewGroupRepo 创建井组仓储。
func NewGroupRepo() *GroupRepo { return &GroupRepo{} }

const groupCols = `id, site_id, code, name, status, version, created_at, updated_at`

func scanGroup(row interface{ Scan(...any) error }) (*domain.WellGroup, error) {
	var g domain.WellGroup
	var created, updated string
	err := row.Scan(&g.ID, &g.SiteID, &g.Code, &g.Name, &g.Status, &g.Version, &created, &updated)
	if err != nil {
		return nil, err
	}
	g.CreatedAt, g.UpdatedAt = strToTime(created), strToTime(updated)
	return &g, nil
}

// Create 井组建档。
func (r *GroupRepo) Create(ctx context.Context, q store.Querier, g *domain.WellGroup) error {
	now := timeToStr(g.CreatedAt)
	res, err := q.ExecContext(ctx,
		`INSERT INTO well_group(site_id, code, name, status, version, created_at, updated_at) VALUES(?,?,?,?,1,?,?)`,
		g.SiteID, g.Code, g.Name, string(g.Status), now, now)
	if err != nil {
		return err
	}
	g.ID, _ = res.LastInsertId()
	g.Version = 1
	return nil
}

// GetByID 按 ID 查询井组。
func (r *GroupRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.WellGroup, error) {
	var out *domain.WellGroup
	err := getOne(ctx, q, "井组", id,
		`SELECT `+groupCols+` FROM well_group WHERE id = ?`,
		func(row *sql.Row) error {
			g, err := scanGroup(row)
			if err != nil {
				return err
			}
			out = g
			return nil
		})
	return out, err
}

// List 井组分页（可按储气库过滤）。
func (r *GroupRepo) List(ctx context.Context, q store.Querier, siteID int64, p domain.PageParams) ([]domain.WellGroup, int64, error) {
	query := `SELECT ` + groupCols + ` FROM well_group WHERE id > ?`
	args := []any{p.Cursor}
	if siteID > 0 {
		query += ` AND site_id = ?`
		args = append(args, siteID)
	}
	query += ` ORDER BY id ASC LIMIT ?`
	args = append(args, p.Limit+1)
	return listPage[domain.WellGroup](ctx, q, query, args, p.Limit,
		func(rows *sql.Rows) (domain.WellGroup, int64, error) {
			g, err := scanGroup(rows)
			if err != nil {
				return domain.WellGroup{}, 0, err
			}
			return *g, g.ID, nil
		})
}

// Update 井组乐观锁更新。
func (r *GroupRepo) Update(ctx context.Context, q store.Querier, g *domain.WellGroup) error {
	return execOptimistic(ctx, q,
		`UPDATE well_group SET name=?, status=?, version=version+1, updated_at=? WHERE id=? AND version=?`,
		g.Name, string(g.Status), timeToStr(time.Now().UTC()), g.ID, g.Version)
}
