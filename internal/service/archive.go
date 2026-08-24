package service

import (
	"context"
	"database/sql"
	"encoding/json"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// CreateSite 创建储气库。
func (s *Service) CreateSite(ctx context.Context, code, name, region string) (*domain.Site, error) {
	if err := domain.ValidateNewSite(code, name); err != nil {
		return nil, err
	}
	site := &domain.Site{
		Code: code, Name: name, Region: region,
		Status: domain.SiteActive, CreatedAt: s.clk.Now(), UpdatedAt: s.clk.Now(),
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.Sites.Create(ctx, tx, site); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "site.create",
			Entity: "site", EntityID: site.Code, Detail: "创建储气库 " + name,
		})
	})
	if err != nil {
		return nil, err
	}
	return site, nil
}

// GetSite 查询储气库。
func (s *Service) GetSite(ctx context.Context, id int64) (*domain.Site, error) {
	return s.Sites.GetByID(ctx, s.txm.DB(), id)
}

// ListSites 储气库分页。
func (s *Service) ListSites(ctx context.Context, cursor, limit int64) ([]domain.Site, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Sites.List(ctx, s.txm.DB(), p)
}

// UpdateSite 更新储气库（乐观锁）。
func (s *Service) UpdateSite(ctx context.Context, id int64, name, region string, version int64) (*domain.Site, error) {
	if name == "" {
		return nil, domain.InvalidArg("储气库名称不能为空")
	}
	site, err := s.Sites.GetByID(ctx, s.txm.DB(), id)
	if err != nil {
		return nil, err
	}
	site.Name, site.Region = name, region
	site.Version = version // 使用调用方提供的版本进行乐观锁校验
	if err := s.Sites.Update(ctx, s.txm.DB(), site); err != nil {
		return nil, err
	}
	return s.Sites.GetByID(ctx, s.txm.DB(), id)
}

// CreateGroup 井组建档。
func (s *Service) CreateGroup(ctx context.Context, siteID int64, code, name string) (*domain.WellGroup, error) {
	if err := domain.ValidateNewGroup(code, name); err != nil {
		return nil, err
	}
	if _, err := s.Sites.GetByID(ctx, s.txm.DB(), siteID); err != nil {
		return nil, err
	}
	g := &domain.WellGroup{
		SiteID: siteID, Code: code, Name: name,
		Status: domain.GroupActive, CreatedAt: s.clk.Now(), UpdatedAt: s.clk.Now(),
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.Groups.Create(ctx, tx, g); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "group.create",
			Entity: "well_group", EntityID: g.Code, Detail: "井组建档 " + name,
		})
	})
	if err != nil {
		return nil, err
	}
	return g, nil
}

// GetGroup 查询井组。
func (s *Service) GetGroup(ctx context.Context, id int64) (*domain.WellGroup, error) {
	return s.Groups.GetByID(ctx, s.txm.DB(), id)
}

// ListGroups 井组分页。
func (s *Service) ListGroups(ctx context.Context, siteID, cursor, limit int64) ([]domain.WellGroup, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Groups.List(ctx, s.txm.DB(), siteID, p)
}

// CreateWellbore 井筒登记。
func (s *Service) CreateWellbore(ctx context.Context, groupID int64, code, name string,
	wellType domain.WellType, risk domain.RiskLevel, depth float64) (*domain.Wellbore, error) {
	if err := domain.ValidateNewWellbore(code, name, wellType, risk, depth); err != nil {
		return nil, err
	}
	if _, err := s.Groups.GetByID(ctx, s.txm.DB(), groupID); err != nil {
		return nil, err
	}
	w := &domain.Wellbore{
		GroupID: groupID, Code: code, Name: name, WellType: wellType, RiskLevel: risk,
		DepthM: depth, Status: domain.WellRegistering, CreatedAt: s.clk.Now(), UpdatedAt: s.clk.Now(),
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.Wellbores.Create(ctx, tx, w); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "wellbore.create",
			Entity: "wellbore", EntityID: w.Code, Detail: "井筒登记 " + name,
		})
	})
	if err != nil {
		return nil, err
	}
	return w, nil
}

// GetWellbore 查询井筒。
func (s *Service) GetWellbore(ctx context.Context, id int64) (*domain.Wellbore, error) {
	return s.Wellbores.GetByID(ctx, s.txm.DB(), id)
}

// ListWellbores 井筒分页。
func (s *Service) ListWellbores(ctx context.Context, groupID, cursor, limit int64) ([]domain.Wellbore, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Wellbores.List(ctx, s.txm.DB(), groupID, p)
}

// AddCasing 套管层登记。
func (s *Service) AddCasing(ctx context.Context, wellboreID int64, layerNo int, layerName string,
	od, wt, top, bottom float64, material string) (*domain.CasingLayer, error) {
	if err := domain.ValidateNewCasing(layerNo, layerName, od, wt, top, bottom); err != nil {
		return nil, err
	}
	w, err := s.Wellbores.GetByID(ctx, s.txm.DB(), wellboreID)
	if err != nil {
		return nil, err
	}
	if bottom > w.DepthM {
		return nil, domain.InvalidArg("套管底深 %.2f 超过井深 %.2f", bottom, w.DepthM)
	}
	if w.Status != domain.WellRegistering {
		return nil, domain.StateConflict("井筒 %d 已完成结构登记，禁止追加套管层", wellboreID)
	}
	c := &domain.CasingLayer{
		WellboreID: wellboreID, LayerNo: layerNo, LayerName: layerName,
		OuterDiameterMM: od, WallThicknessMM: wt, TopDepthM: top, BottomDepthM: bottom,
		Material: material, CreatedAt: s.clk.Now(), UpdatedAt: s.clk.Now(),
	}
	if err := s.Casings.Create(ctx, s.txm.DB(), c); err != nil {
		return nil, err
	}
	return c, nil
}

// ListCasings 套管层列表。
func (s *Service) ListCasings(ctx context.Context, wellboreID int64) ([]domain.CasingLayer, error) {
	return s.Casings.ListByWellbore(ctx, s.txm.DB(), wellboreID)
}

// CompleteStructure 结构登记完成：生成结构快照并迁移井筒状态。
func (s *Service) CompleteStructure(ctx context.Context, wellboreID, version int64) (*domain.StructureSnapshot, error) {
	var snap *domain.StructureSnapshot
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		w, err := s.Wellbores.GetByID(ctx, tx, wellboreID)
		if err != nil {
			return err
		}
		if err := w.Transit(domain.WellReady); err != nil {
			return err
		}
		casings, err := s.Casings.ListByWellbore(ctx, tx, wellboreID)
		if err != nil {
			return err
		}
		if len(casings) == 0 {
			return domain.Precondition("井筒 %d 至少登记一层套管才能完成结构登记", wellboreID)
		}
		payload, err := s.buildSnapshotPayload(ctx, tx, w, casings)
		if err != nil {
			return err
		}
		snap = &domain.StructureSnapshot{
			WellboreID: wellboreID, Source: "manual", Payload: payload, CreatedAt: s.clk.Now(),
		}
		if err := s.Snapshots.Create(ctx, tx, snap); err != nil {
			return err
		}
		if err := s.Wellbores.UpdateStatus(ctx, tx, wellboreID, version,
			domain.WellReady, domain.FormatTime(s.clk.Now())); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "wellbore.structure_complete",
			Entity: "wellbore", EntityID: w.Code, Detail: "结构登记完成，生成快照",
		})
	})
	if err != nil {
		return nil, err
	}
	return snap, nil
}

// buildSnapshotPayload 组装结构快照 JSON。
func (s *Service) buildSnapshotPayload(ctx context.Context, q store.Querier,
	w *domain.Wellbore, casings []domain.CasingLayer) (string, error) {
	sensors, err := s.Sensors.ListByWellbore(ctx, q, w.ID)
	if err != nil {
		return "", err
	}
	payload := domain.StructureSnapshotPayload{Wellbore: *w, Casings: casings}
	for _, sn := range sensors {
		payload.Sensors = append(payload.Sensors, domain.SensorSnapshotIt{
			ID: sn.ID, Code: sn.Code, Position: sn.Position,
			RangeMin: sn.RangeMinMPa, RangeMax: sn.RangeMaxMPa,
			Calibrated: sn.Status == domain.SensorActive,
		})
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ListSnapshots 结构快照分页。
func (s *Service) ListSnapshots(ctx context.Context, wellboreID, cursor, limit int64) ([]domain.StructureSnapshot, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Snapshots.ListByWellbore(ctx, s.txm.DB(), wellboreID, p)
}
