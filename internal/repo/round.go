package repo

import (
	"context"
	"database/sql"
	"errors"

	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// RoundRepo 检测轮次仓储。
type RoundRepo struct{}

// NewRoundRepo 创建轮次仓储。
func NewRoundRepo() *RoundRepo { return &RoundRepo{} }

const roundCols = `id, wellbore_id, round_no, reason, status, opened_at, sealed_at, version`

func scanRound(row interface{ Scan(...any) error }) (*domain.DetectionRound, error) {
	var r domain.DetectionRound
	var opened string
	var sealed sql.NullString
	err := row.Scan(&r.ID, &r.WellboreID, &r.RoundNo, &r.Reason, &r.Status, &opened, &sealed, &r.Version)
	if err != nil {
		return nil, err
	}
	r.OpenedAt = strToTime(opened)
	r.SealedAt = scanNullTime(sealed)
	return &r, nil
}

// Create 打开新轮次。
func (r *RoundRepo) Create(ctx context.Context, q store.Querier, rd *domain.DetectionRound) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO detection_round(wellbore_id, round_no, reason, status, opened_at, version) VALUES(?,?,?,?,?,1)`,
		rd.WellboreID, rd.RoundNo, string(rd.Reason), string(rd.Status), timeToStr(rd.OpenedAt))
	if err != nil {
		return err
	}
	rd.ID, _ = res.LastInsertId()
	rd.Version = 1
	return nil
}

// GetByID 按 ID 查询轮次。
func (r *RoundRepo) GetByID(ctx context.Context, q store.Querier, id int64) (*domain.DetectionRound, error) {
	var out *domain.DetectionRound
	err := getOne(ctx, q, "检测轮次", id,
		`SELECT `+roundCols+` FROM detection_round WHERE id = ?`,
		func(row *sql.Row) error {
			r, err := scanRound(row)
			if err != nil {
				return err
			}
			out = r
			return nil
		})
	return out, err
}

// NextRoundNo 计算井筒下一轮次号。
func (r *RoundRepo) NextRoundNo(ctx context.Context, q store.Querier, wellboreID int64) (int, error) {
	var n sql.NullInt64
	err := q.QueryRowContext(ctx,
		`SELECT MAX(round_no) FROM detection_round WHERE wellbore_id = ?`, wellboreID).Scan(&n)
	if err != nil {
		return 0, err
	}
	if !n.Valid {
		return 1, nil
	}
	return int(n.Int64) + 1, nil
}

// ListByWellbore 井筒轮次分页。
func (r *RoundRepo) ListByWellbore(ctx context.Context, q store.Querier, wellboreID int64, p domain.PageParams) ([]domain.DetectionRound, int64, error) {
	return listPage[domain.DetectionRound](ctx, q,
		`SELECT `+roundCols+` FROM detection_round WHERE wellbore_id = ? AND id > ? ORDER BY id ASC LIMIT ?`,
		[]any{wellboreID, p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.DetectionRound, int64, error) {
			rd, err := scanRound(rows)
			if err != nil {
				return domain.DetectionRound{}, 0, err
			}
			return *rd, rd.ID, nil
		})
}

// ListOpenByReason 查询所有井筒中指定原因的开放轮次。
func (r *RoundRepo) ListOpenByReason(ctx context.Context, q store.Querier,
	reason domain.RoundReason) ([]domain.DetectionRound, error) {
	rows, err := q.QueryContext(ctx,
		`SELECT `+roundCols+` FROM detection_round
		 WHERE status = 'open' AND reason = ? ORDER BY opened_at ASC, id ASC`, string(reason))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.DetectionRound
	for rows.Next() {
		rd, err := scanRound(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rd)
	}
	return out, rows.Err()
}

// OpenByWellboreAndReason 查询指定井筒当前 open 的指定原因轮次（至多一条）。
// 每个计划只能复用本井筒的开放轮次，绝不可跨井筒复用。
func (r *RoundRepo) OpenByWellboreAndReason(ctx context.Context, q store.Querier,
	wellboreID int64, reason domain.RoundReason) (*domain.DetectionRound, error) {
	row := q.QueryRowContext(ctx,
		`SELECT `+roundCols+` FROM detection_round
		 WHERE wellbore_id = ? AND reason = ? AND status = 'open'
		 ORDER BY opened_at DESC, id DESC LIMIT 1`, wellboreID, string(reason))
	rd, err := scanRound(row)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return rd, nil
}

// Seal 封存轮次（乐观锁）。
func (r *RoundRepo) Seal(ctx context.Context, q store.Querier, id, version int64, sealedAt string) error {
	return execOptimistic(ctx, q,
		`UPDATE detection_round SET status='sealed', sealed_at=?, version=version+1 WHERE id=? AND version=? AND status='open'`,
		sealedAt, id, version)
}

// Supersede 取代轮次（旧证据只读）。
func (r *RoundRepo) Supersede(ctx context.Context, q store.Querier, id int64) error {
	_, err := q.ExecContext(ctx,
		`UPDATE detection_round SET status='superseded', version=version+1 WHERE id=? AND status IN ('open','sealed')`, id)
	return err
}

// SnapshotRepo 结构快照仓储。
type SnapshotRepo struct{}

// NewSnapshotRepo 创建快照仓储。
func NewSnapshotRepo() *SnapshotRepo { return &SnapshotRepo{} }

// Create 保存快照（payload 永不可变，仅插入）。
func (r *SnapshotRepo) Create(ctx context.Context, q store.Querier, s *domain.StructureSnapshot) error {
	res, err := q.ExecContext(ctx,
		`INSERT INTO structure_snapshot(wellbore_id, round_id, source, payload, created_at) VALUES(?,?,?,?,?)`,
		s.WellboreID, s.RoundID, s.Source, s.Payload, timeToStr(s.CreatedAt))
	if err != nil {
		return err
	}
	s.ID, _ = res.LastInsertId()
	return nil
}

// ListByWellbore 井筒快照分页。
func (r *SnapshotRepo) ListByWellbore(ctx context.Context, q store.Querier, wellboreID int64, p domain.PageParams) ([]domain.StructureSnapshot, int64, error) {
	return listPage[domain.StructureSnapshot](ctx, q,
		`SELECT id, wellbore_id, round_id, source, payload, created_at FROM structure_snapshot WHERE wellbore_id = ? AND id > ? ORDER BY id ASC LIMIT ?`,
		[]any{wellboreID, p.Cursor, p.Limit + 1}, p.Limit,
		func(rows *sql.Rows) (domain.StructureSnapshot, int64, error) {
			var s domain.StructureSnapshot
			var created string
			if err := rows.Scan(&s.ID, &s.WellboreID, &s.RoundID, &s.Source, &s.Payload, &created); err != nil {
				return domain.StructureSnapshot{}, 0, err
			}
			s.CreatedAt = strToTime(created)
			return s, s.ID, nil
		})
}
