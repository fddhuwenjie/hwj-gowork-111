package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// computePreconditionGaps 计算注采前置条件缺口（复核与查询共用）。
func (s *Service) computePreconditionGaps(ctx context.Context, q store.Querier,
	plan *domain.Plan) ([]string, error) {
	var gaps []string
	gaps = make([]string, 0)
	w, err := s.Wellbores.GetByID(ctx, q, plan.WellboreID)
	if err != nil {
		return nil, err
	}
	if w.Status == domain.WellSuspended {
		gaps = append(gaps, "井筒处于暂停注采状态")
	}
	// 未关闭异常阻断。
	open, err := s.Anomalies.ListOpenByWellbore(ctx, q, plan.WellboreID)
	if err != nil {
		return nil, err
	}
	for _, a := range open {
		gaps = append(gaps, fmt.Sprintf("存在未关闭异常 #%d（%s/%s）", a.ID, a.AnomalyType, a.Severity))
	}
	// 压力试验缺口阻断：计划必须覆盖规则要求的全部阶段且全部通过。
	tests, err := s.Tests.ListByPlan(ctx, q, plan.ID)
	if err != nil {
		return nil, err
	}
	byStage := map[int]domain.TestStatus{}
	for _, t := range tests {
		byStage[t.StageNo] = t.Status
	}
	required := 1
	if rule, err := s.Rules.GetByID(ctx, q, plan.RuleVersionID); err == nil {
		required = rule.RequiredStages
	}
	for stage := 1; stage <= required; stage++ {
		st, ok := byStage[stage]
		if !ok {
			gaps = append(gaps, fmt.Sprintf("缺少第 %d 阶段压力试验", stage))
			continue
		}
		if st == domain.TestGap {
			gaps = append(gaps, fmt.Sprintf("第 %d 阶段压力试验存在读数缺口", stage))
		}
		if st == domain.TestCollecting {
			gaps = append(gaps, fmt.Sprintf("第 %d 阶段压力试验未封存", stage))
		}
		if st == domain.TestFailed {
			gaps = append(gaps, fmt.Sprintf("第 %d 阶段压力试验未通过", stage))
		}
	}
	// 隔离必须在役。
	iso, err := s.Isolations.ActiveByPlan(ctx, q, plan.ID)
	if err != nil {
		return nil, err
	}
	if iso == nil {
		gaps = append(gaps, "计划在役井口隔离缺失")
	}
	// 传感器校准必须覆盖计划窗口与阈值区间。
	sensors, err := s.Sensors.ListByWellbore(ctx, q, plan.WellboreID)
	if err != nil {
		return nil, err
	}
	activeCount := 0
	for _, sn := range sensors {
		if sn.Status != domain.SensorActive {
			continue
		}
		activeCount++
		if !sn.CalibrationCovers(plan.FrozenMinPressure, plan.FrozenMaxPressure,
			plan.PlannedStart, plan.PlannedEnd) {
			gaps = append(gaps, fmt.Sprintf("传感器 %s 校准未覆盖计划检测区间", sn.Code))
		}
	}
	if activeCount == 0 {
		gaps = append(gaps, "井筒无在役传感器")
	}
	// 腐蚀证据：最近一次检测不得 fail。
	corr, err := s.Corrosions.LatestByWellbore(ctx, q, plan.WellboreID)
	if err != nil {
		return nil, err
	}
	if corr == nil {
		gaps = append(gaps, "缺少腐蚀检测证据")
	} else if corr.Conclusion == domain.CorrosionFail {
		gaps = append(gaps, fmt.Sprintf("最近腐蚀检测结论为 fail（报告 %s）", corr.ReportNo))
	}
	// 冻结快照存在。
	if plan.FrozenSnapshotID == 0 {
		gaps = append(gaps, "计划未冻结结构快照")
	}
	return gaps, nil
}

// ReviewPlan 完整性复核：前置条件齐备 → reviewing，否则 → rejected。
func (s *Service) ReviewPlan(ctx context.Context, planID, version int64, reviewer string) ([]string, error) {
	if reviewer == "" {
		return nil, domain.InvalidArg("复核人不能为空")
	}
	var gaps []string
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		plan, err := s.Plans.GetByID(ctx, tx, planID)
		if err != nil {
			return err
		}
		if err := plan.Transit(domain.PlanReviewing); err != nil {
			return err
		}
		gaps, err = s.computePreconditionGaps(ctx, tx, plan)
		if err != nil {
			return err
		}
		to := domain.PlanReviewing
		if len(gaps) > 0 {
			to = domain.PlanRejected
		}
		now := s.clk.Now()
		if err := s.Plans.TransitStatus(ctx, tx, planID, version, to, domain.FormatTime(now)); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: reviewer, Action: "plan.review",
			Entity: "plan", EntityID: plan.PlanNo,
			Detail: fmt.Sprintf("完整性复核：缺口 %d 项，结果 %s", len(gaps), to),
		})
	})
	if err != nil {
		return nil, err
	}
	return gaps, nil
}

// IssuePermit 签发注采许可（事务：复核前置条件 + 签发 + 计划迁移，失败完整回滚）。
// 签发后许可即为事实记录；迟到读数不得覆盖。
func (s *Service) IssuePermit(ctx context.Context, planID, version int64, permitNo, reviewer string,
	validFrom, validTo time.Time) (*domain.Permit, error) {
	if permitNo == "" {
		return nil, domain.InvalidArg("许可编号不能为空")
	}
	if err := domain.ValidateIssue(reviewer, validFrom, validTo); err != nil {
		return nil, err
	}
	var permit *domain.Permit
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		plan, err := s.Plans.GetByID(ctx, tx, planID)
		if err != nil {
			return err
		}
		if err := plan.Transit(domain.PlanPermitted); err != nil {
			return err
		}
		// 复核：存在未关闭异常或试验缺口时禁止签发。
		gaps, err := s.computePreconditionGaps(ctx, tx, plan)
		if err != nil {
			return err
		}
		if len(gaps) > 0 {
			return domain.Precondition("注采前置条件不满足: %s", joinGaps(gaps))
		}
		// 同一计划不得重复签发。
		existing, err := s.Permits.GetByPlan(ctx, tx, planID)
		if err != nil {
			return err
		}
		if existing != nil {
			return domain.StateConflict("计划 %d 已签发许可 %s", planID, existing.PermitNo)
		}
		now := s.clk.Now()
		permit = &domain.Permit{
			PermitNo: permitNo, PlanID: planID, WellboreID: plan.WellboreID, Kind: plan.Kind,
			IssuedAt: now, ValidFrom: validFrom, ValidTo: validTo, Status: domain.PermitIssued,
			RuleVersionID: plan.RuleVersionID, SnapshotID: plan.FrozenSnapshotID,
			Reviewer: reviewer, CreatedAt: now,
		}
		if err := s.Permits.Create(ctx, tx, permit); err != nil {
			permit.SnapshotID = plan.FrozenSnapshotID
			return err
		}
		// 许可创建与计划迁移必须原子完成：用调用方携带的 version 做乐观锁，
		// 版本不一致则返回 version_conflict，事务整体回滚（含已签发的许可与审计）。
		if err := s.Plans.TransitStatus(ctx, tx, planID, version,
			domain.PlanPermitted, domain.FormatTime(now)); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: reviewer, Action: "permit.issue",
			Entity: "permit", EntityID: permitNo,
			Detail: fmt.Sprintf("许可签发：计划 %s，有效期 [%s, %s]",
				plan.PlanNo, domain.FormatTime(validFrom), domain.FormatTime(validTo)),
		})
	})
	if err != nil {
		return nil, err
	}
	return permit, nil
}

// joinGaps 拼接缺口描述。
func joinGaps(gaps []string) string {
	out := ""
	for i, g := range gaps {
		if i > 0 {
			out += "；"
		}
		out += g
	}
	return out
}

// GetPermit 查询许可。
func (s *Service) GetPermit(ctx context.Context, id int64) (*domain.Permit, error) {
	return s.Permits.GetByID(ctx, s.txm.DB(), id)
}

// ListPermits 许可分页。
func (s *Service) ListPermits(ctx context.Context, wellboreID, cursor, limit int64) ([]domain.Permit, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Permits.List(ctx, s.txm.DB(), wellboreID, p)
}

// RevokePermit 撤销许可（乐观锁）。
func (s *Service) RevokePermit(ctx context.Context, id, version int64, operator string) (*domain.Permit, error) {
	if operator == "" {
		return nil, domain.InvalidArg("操作人不能为空")
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := s.Permits.GetByID(ctx, tx, id); err != nil {
			return err
		}
		if err := s.Permits.Revoke(ctx, tx, id, version); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: operator, Action: "permit.revoke",
			Entity: "permit", EntityID: itoa(id), Detail: "许可撤销",
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Permits.GetByID(ctx, s.txm.DB(), id)
}
