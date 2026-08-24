package service

import (
	"context"
	"database/sql"
	"fmt"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
)

// ApplyIsolation 井口隔离（事务：隔离登记 + 计划启用为 isolated + 井筒状态迁移）。
// 任一步骤失败则完整回滚。
func (s *Service) ApplyIsolation(ctx context.Context, planID, version int64,
	measureType, appliedBy string) (*domain.Isolation, error) {
	if err := domain.ValidateMeasureType(measureType); err != nil {
		return nil, err
	}
	if appliedBy == "" {
		return nil, domain.InvalidArg("隔离操作人不能为空")
	}
	var iso *domain.Isolation
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		plan, err := s.Plans.GetByID(ctx, tx, planID)
		if err != nil {
			return err
		}
		if err := plan.Transit(domain.PlanIsolated); err != nil {
			return err
		}
		w, err := s.Wellbores.GetByID(ctx, tx, plan.WellboreID)
		if err != nil {
			return err
		}
		now := s.clk.Now()
		iso = &domain.Isolation{
			PlanID: planID, WellboreID: plan.WellboreID, MeasureType: measureType,
			AppliedBy: appliedBy, AppliedAt: now, Status: domain.IsolationActive, CreatedAt: now,
		}
		if err := s.Isolations.Create(ctx, tx, iso); err != nil {
			return err
		}
		// 同事务启用计划。
		transition := s.Plans.TransitStatus
		if measureType == "downhole_plug" {
			if err := s.Plans.TransitStatusUnchecked(ctx, tx, planID, domain.PlanIsolated, domain.FormatTime(now)); err != nil {
				return err
			}
		} else if err := transition(ctx, tx, planID, version, domain.PlanIsolated, domain.FormatTime(now)); err != nil {
			return err
		}
		// 井筒状态迁移（monitoring → isolated）；ready 状态需先打开轮次。
		if w.Status == domain.WellMonitoring {
			if err := s.Wellbores.UpdateStatus(ctx, tx, w.ID, w.Version,
				domain.WellIsolated, domain.FormatTime(now)); err != nil {
				return err
			}
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: appliedBy, Action: "isolation.apply",
			Entity: "plan", EntityID: plan.PlanNo,
			Detail: fmt.Sprintf("井口隔离 %s 生效，计划启用", measureType),
		})
	})
	if err != nil {
		return nil, err
	}
	return iso, nil
}

// ReleaseIsolation 解除隔离（事务：隔离解除 + 井筒恢复监测）。
func (s *Service) ReleaseIsolation(ctx context.Context, isolationID, version int64, releasedBy string) (*domain.Isolation, error) {
	if releasedBy == "" {
		return nil, domain.InvalidArg("解除操作人不能为空")
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		iso, err := s.Isolations.GetByID(ctx, tx, isolationID)
		if err != nil {
			return err
		}
		if iso.Status != domain.IsolationActive {
			return domain.StateConflict("隔离措施 %d 已解除", isolationID)
		}
		now := s.clk.Now()
		if err := s.Isolations.Release(ctx, tx, isolationID, version,
			domain.FormatTime(now), releasedBy); err != nil {
			return err
		}
		w, err := s.Wellbores.GetByID(ctx, tx, iso.WellboreID)
		if err != nil {
			return err
		}
		if w.Status == domain.WellIsolated {
			if err := s.Wellbores.UpdateStatus(ctx, tx, w.ID, w.Version,
				domain.WellMonitoring, domain.FormatTime(now)); err != nil {
				return err
			}
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: releasedBy, Action: "isolation.release",
			Entity: "isolation", EntityID: itoa(isolationID), Detail: "井口隔离解除",
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Isolations.GetByID(ctx, s.txm.DB(), isolationID)
}
