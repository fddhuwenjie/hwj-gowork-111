package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// SubmitPlan 注采计划申报：冻结井筒结构快照、风险等级、压力阈值与规则版本。
func (s *Service) SubmitPlan(ctx context.Context, wellboreID int64, planNo string, kind domain.PlanKind,
	target float64, start, end time.Time, ruleVersionID int64) (*domain.Plan, error) {
	if err := domain.ValidateNewPlan(planNo, kind, target, start, end); err != nil {
		return nil, err
	}
	var plan *domain.Plan
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		w, err := s.Wellbores.GetByID(ctx, tx, wellboreID)
		if err != nil {
			return err
		}
		if w.Status == domain.WellRegistering {
			return domain.Precondition("井筒 %d 尚未完成结构登记，禁止申报计划", wellboreID)
		}
		if !w.CanApplyKind(kind) {
			return domain.Precondition("井型 %s 不允许申报 %s 计划", w.WellType, kind)
		}
		rule, err := s.Rules.GetByID(ctx, tx, ruleVersionID)
		if err != nil {
			return err
		}
		if rule.Status != domain.RulePublished {
			return domain.Precondition("规则版本 %d 未发布，禁止用于计划申报", ruleVersionID)
		}
		if target > rule.MaxPressureMPa || target < rule.MinPressureMPa {
			return domain.Precondition("目标压力 %.3f 超出规则阈值 [%.3f, %.3f]",
				target, rule.MinPressureMPa, rule.MaxPressureMPa)
		}
		// 冻结：结构快照 + 风险等级 + 压力阈值 + 规则版本。
		casings, err := s.Casings.ListByWellbore(ctx, tx, wellboreID)
		if err != nil {
			return err
		}
		payload, err := s.buildSnapshotPayload(ctx, tx, w, casings)
		if err != nil {
			return err
		}
		snap := &domain.StructureSnapshot{
			WellboreID: wellboreID, Source: "plan_freeze", Payload: payload, CreatedAt: s.clk.Now(),
		}
		if err := s.Snapshots.Create(ctx, tx, snap); err != nil {
			return err
		}
		now := s.clk.Now()
		plan = &domain.Plan{
			PlanNo: planNo, WellboreID: wellboreID, Kind: kind, TargetPressureMPa: target,
			PlannedStart: start, PlannedEnd: end, Status: domain.PlanSubmitted,
			RuleVersionID: ruleVersionID, FrozenRiskLevel: string(w.RiskLevel),
			FrozenMinPressure: rule.MinPressureMPa, FrozenMaxPressure: rule.MaxPressureMPa,
			FrozenSnapshotID: snap.ID, FrozenAt: &now, CreatedAt: now, UpdatedAt: now,
		}
		if err := s.Plans.Create(ctx, tx, plan); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "plan.submit",
			Entity: "plan", EntityID: planNo,
			Detail: fmt.Sprintf("计划申报并冻结：快照=%d 风险=%s 阈值=[%.3f,%.3f] 规则=%d",
				snap.ID, w.RiskLevel, rule.MinPressureMPa, rule.MaxPressureMPa, ruleVersionID),
		})
	})
	if err != nil {
		return nil, err
	}
	return plan, nil
}

// GetPlan 查询计划。
func (s *Service) GetPlan(ctx context.Context, id int64) (*domain.Plan, error) {
	return s.Plans.GetByID(ctx, s.txm.DB(), id)
}

// ListPlans 计划分页。
func (s *Service) ListPlans(ctx context.Context, wellboreID, cursor, limit int64) ([]domain.Plan, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Plans.List(ctx, s.txm.DB(), wellboreID, p)
}

// PlanConflict 相邻井计划冲突条目。
type PlanConflict struct {
	WellboreID   int64           `json:"wellbore_id"`
	WellboreCode string          `json:"wellbore_code"`
	PlanID       int64           `json:"plan_id"`
	PlanNo       string          `json:"plan_no"`
	Kind         domain.PlanKind `json:"kind"`
	OverlapStart time.Time       `json:"overlap_start"`
	OverlapEnd   time.Time       `json:"overlap_end"`
	Level        string          `json:"level"` // blocking / warning
	Reason       string          `json:"reason"`
}

// ComputeConflicts 计算计划在同井组内的相邻井冲突。
func (s *Service) ComputeConflicts(ctx context.Context, q store.Querier, plan *domain.Plan) ([]PlanConflict, error) {
	w, err := s.Wellbores.GetByID(ctx, q, plan.WellboreID)
	if err != nil {
		return nil, err
	}
	neighbors, err := s.Wellbores.ListByGroup(ctx, q, w.GroupID)
	if err != nil {
		return nil, err
	}
	var conflicts []PlanConflict
	for _, nb := range neighbors {
		if nb.ID == w.ID {
			continue
		}
		plans, err := s.Plans.ListActiveByWellbore(ctx, q, nb.ID)
		if err != nil {
			return nil, err
		}
		for _, other := range plans {
			if other.ID == plan.ID {
				continue
			}
			// rejected/cancelled 为终态且不会实际注采，不参与冲突校核；
			// permitted（已批准）代表该井将在计划窗口内实际注采，必须参与校核。
			if other.Status == domain.PlanRejected || other.Status == domain.PlanCancelled {
				continue
			}
			if other.PlannedStart.IsZero() || other.PlannedEnd.IsZero() {
				continue
			}
			// 时间窗重叠判定。
			start := maxTime(plan.PlannedStart, other.PlannedStart)
			end := minTime(plan.PlannedEnd, other.PlannedEnd)
			if !start.Before(end) {
				continue
			}
			level := "warning"
			reason := "同井组相邻井计划时间窗重叠"
			if other.Kind != plan.Kind {
				level = "blocking"
				reason = "同井组相邻井存在反向注采计划重叠，压力干扰风险"
			}
			conflicts = append(conflicts, PlanConflict{
				WellboreID: nb.ID, WellboreCode: nb.Code, PlanID: other.ID, PlanNo: other.PlanNo,
				Kind: other.Kind, OverlapStart: start, OverlapEnd: end, Level: level, Reason: reason,
			})
		}
	}
	return conflicts, nil
}

// NeighborCheck 相邻井影响校核：无阻断冲突则计划进入 neighbor_checked。
func (s *Service) NeighborCheck(ctx context.Context, planID, version int64) ([]PlanConflict, error) {
	var conflicts []PlanConflict
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		plan, err := s.Plans.GetByID(ctx, tx, planID)
		if err != nil {
			return err
		}
		if err := plan.Transit(domain.PlanNeighborChecked); err != nil {
			return err
		}
		conflicts, err = s.ComputeConflicts(ctx, tx, plan)
		if err != nil {
			return err
		}
		blocking := 0
		for _, c := range conflicts {
			if c.Level == "blocking" {
				blocking++
			}
		}
		resultJSON, _ := json.Marshal(conflicts)
		to := domain.PlanNeighborChecked
		if blocking > 0 {
			to = domain.PlanRejected
		}
		if err := s.Plans.SaveNeighborCheck(ctx, tx, planID, version,
			string(resultJSON), to, domain.FormatTime(s.clk.Now())); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "plan.neighbor_check",
			Entity: "plan", EntityID: plan.PlanNo,
			Detail: fmt.Sprintf("相邻井校核：冲突 %d 项（阻断 %d 项），结果 %s", len(conflicts), blocking, to),
		})
	})
	if err != nil {
		return nil, err
	}
	return conflicts, nil
}

// GetPlanConflicts 查询相邻井计划冲突（只读计算）。
func (s *Service) GetPlanConflicts(ctx context.Context, planID int64) ([]PlanConflict, error) {
	plan, err := s.Plans.GetByID(ctx, s.txm.DB(), planID)
	if err != nil {
		return nil, err
	}
	return s.ComputeConflicts(ctx, s.txm.DB(), plan)
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
