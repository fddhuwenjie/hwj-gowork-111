package service

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// SealTestResult 封存结果。
type SealTestResult struct {
	Test          *domain.PressureTest `json:"test"`
	Gaps          []string             `json:"gaps,omitempty"`
	AnomalyIDs    []int64              `json:"anomaly_ids,omitempty"`
	RoundSealed   bool                 `json:"round_sealed"`
	PlanCompleted bool                 `json:"plan_completed"`
}

// SealTest 读数封存（事务：完整性校验 + 异常生成 + 状态迁移，失败完整回滚）。
func (s *Service) SealTest(ctx context.Context, testID, version int64) (*SealTestResult, error) {
	result := &SealTestResult{}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		test, err := s.Tests.GetByID(ctx, tx, testID)
		if err != nil {
			return err
		}
		if test.Status != domain.TestCollecting {
			return domain.StateConflict("试验 %d 已封存，禁止重复封存", testID)
		}
		round, err := s.Rounds.GetByID(ctx, tx, test.RoundID)
		if err != nil {
			return err
		}
		if round.Status == domain.RoundSuperseded {
			return domain.StateConflict("轮次 %d 已被取代，证据只读", round.ID)
		}
		minP, maxP, maxDev, requiredStages, plan, err := s.thresholdsFor(ctx, tx, test)
		if err != nil {
			return err
		}
		sensors, err := s.Sensors.ListByWellbore(ctx, tx, round.WellboreID)
		if err != nil {
			return err
		}
		var activeIDs []int64
		for _, sn := range sensors {
			if sn.Status == domain.SensorActive {
				activeIDs = append(activeIDs, sn.ID)
			}
		}
		if len(activeIDs) == 0 {
			return domain.Precondition("井筒 %d 无在役传感器，无法封存", round.WellboreID)
		}
		readings, err := s.Readings.ListByTest(ctx, tx, testID)
		if err != nil {
			return err
		}
		var valid []domain.PressureReading
		for _, rd := range readings {
			if !rd.IsLate {
				valid = append(valid, rd)
			}
		}
		// 按到达序号排序：时间顺序校验基于采集到达顺序。
		sort.SliceStable(valid, func(i, j int) bool { return valid[i].Seq < valid[j].Seq })
		now := s.clk.Now()
		// 完整性校验：每个在役传感器在本试验阶段必须有按时间递增的读数。
		gaps := domain.CheckStageCompleteness(activeIDs, test.StageNo, valid)
		if len(gaps) > 0 {
			result.Gaps = gaps
			if err := s.Tests.Seal(ctx, tx, testID, version, domain.TestGap, domain.FormatTime(now)); err != nil {
				return err
			}
			result.Test, _ = s.Tests.GetByID(ctx, tx, testID)
			return s.rejectPlan(ctx, tx, plan, now,
				fmt.Sprintf("试验 %d 存在 %d 项读数缺口", testID, len(gaps)))
		}
		// 越限分类 → 同事务异常生成。
		anomalyIDs, err := s.generateAnomalies(ctx, tx, round, test, valid, minP, maxP, maxDev, now)
		if err != nil {
			return err
		}
		result.AnomalyIDs = anomalyIDs
		status := domain.TestPassed
		if len(anomalyIDs) > 0 {
			status = domain.TestFailed
		}
		if err := s.Tests.Seal(ctx, tx, testID, version, status, domain.FormatTime(now)); err != nil {
			return err
		}
		// 试验失败 → 计划驳回（同事务）。
		if status == domain.TestFailed {
			if err := s.rejectPlan(ctx, tx, plan, now,
				fmt.Sprintf("试验 %d 未通过并产生 %d 个异常", testID, len(anomalyIDs))); err != nil {
				return err
			}
		}
		// critical 异常 → 井筒暂停注采（同事务）。
		if len(anomalyIDs) > 0 {
			if err := s.suspendWellboreIfCritical(ctx, tx, round.WellboreID); err != nil {
				return err
			}
		}
		// 轮次内全部试验封存 → 轮次封存。
		tests, err := s.Tests.ListByRound(ctx, tx, round.ID)
		if err != nil {
			return err
		}
		allSealed := true
		for _, t := range tests {
			if t.ID != testID && t.Status == domain.TestCollecting {
				allSealed = false
				break
			}
		}
		if allSealed && round.Status == domain.RoundOpen {
			if err := s.Rounds.Seal(ctx, tx, round.ID, round.Version, domain.FormatTime(now)); err != nil {
				return err
			}
			result.RoundSealed = true
		}
		if plan != nil {
			completed, err := s.maybeCompletePlan(ctx, tx, plan, requiredStages, now)
			if err != nil {
				return err
			}
			result.PlanCompleted = completed
		}
		if err := s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "test.seal",
			Entity: "pressure_test", EntityID: itoa(testID),
			Detail: fmt.Sprintf("试验封存：结果 %s，异常 %d 个", status, len(anomalyIDs)),
		}); err != nil {
			return err
		}
		result.Test, err = s.Tests.GetByID(ctx, tx, testID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// thresholdsFor 解析试验适用的压力阈值与阶段数：计划冻结优先，否则最新发布规则。
func (s *Service) thresholdsFor(ctx context.Context, q store.Querier,
	test *domain.PressureTest) (minP, maxP, maxDev float64, requiredStages int, plan *domain.Plan, err error) {
	requiredStages = 1
	if test.PlanID > 0 {
		plan, err = s.Plans.GetByID(ctx, q, test.PlanID)
		if err != nil {
			return
		}
		minP, maxP = plan.FrozenMinPressure, plan.FrozenMaxPressure
		var rule *domain.RuleVersion
		rule, err = s.Rules.GetByID(ctx, q, plan.RuleVersionID)
		if err != nil {
			return
		}
		maxDev = rule.MaxStageDeviation
		requiredStages = rule.RequiredStages
		return
	}
	var rule *domain.RuleVersion
	rule, err = s.latestPublishedRule(ctx, q)
	if err != nil {
		return
	}
	if rule != nil {
		minP, maxP = rule.MinPressureMPa, rule.MaxPressureMPa
		maxDev = rule.MaxStageDeviation
		requiredStages = rule.RequiredStages
	} else {
		maxP, maxDev = 1e9, 1e9
	}
	return
}

// filterUpToStage 保留给计划级阶段汇总场景使用。
func filterUpToStage(readings []domain.PressureReading, stageNo int) []domain.PressureReading {
	var out []domain.PressureReading
	for _, rd := range readings {
		if rd.StageNo <= stageNo {
			out = append(out, rd)
		}
	}
	return out
}

// generateAnomalies 对越限读数生成异常（同事务）；重复 (test,sensor,type) 不重复生成。
func (s *Service) generateAnomalies(ctx context.Context, q store.Querier, round *domain.DetectionRound,
	test *domain.PressureTest, readings []domain.PressureReading,
	minP, maxP, maxDev float64, now time.Time) ([]int64, error) {
	var ids []int64
	seen := map[string]bool{}
	for _, rd := range readings {
		atype, severity, bad := domain.ClassifyPressure(rd.PressureMPa, minP, maxP, test.TargetPressure, maxDev)
		if !bad {
			continue
		}
		key := fmt.Sprintf("%d-%d-%s", test.ID, rd.SensorID, atype)
		if seen[key] {
			continue
		}
		seen[key] = true
		a := &domain.Anomaly{
			WellboreID: round.WellboreID, RoundID: round.ID, TestID: test.ID, SensorID: rd.SensorID,
			AnomalyType: atype, Severity: severity, Status: domain.AnomalyOpen,
			Description: fmt.Sprintf("试验 %d 阶段 %d 传感器 %d 读数 %.3f MPa 越限（阈值 [%.3f, %.3f]，目标 %.3f）",
				test.ID, rd.StageNo, rd.SensorID, rd.PressureMPa, minP, maxP, test.TargetPressure),
			DetectedAt: now,
		}
		if err := s.Anomalies.Create(ctx, q, a); err != nil {
			return nil, err
		}
		ids = append(ids, a.ID)
		if err := s.audit.Record(ctx, q, audit.Entry{
			At: now, Actor: "system", Action: "anomaly.raise",
			Entity: "anomaly", EntityID: itoa(a.ID), Detail: a.Description,
		}); err != nil {
			return nil, err
		}
	}
	return ids, nil
}

// rejectPlan 试验失败/缺口时驳回计划（同事务）。
func (s *Service) rejectPlan(ctx context.Context, q store.Querier, plan *domain.Plan, now time.Time, reason string) error {
	if plan == nil {
		return nil
	}
	if plan.Status != domain.PlanTesting {
		return nil
	}
	if err := s.Plans.TransitStatus(ctx, q, plan.ID, plan.Version, domain.PlanRejected, domain.FormatTime(now)); err != nil {
		return err
	}
	return s.audit.Record(ctx, q, audit.Entry{
		At: now, Actor: "system", Action: "plan.reject",
		Entity: "plan", EntityID: plan.PlanNo, Detail: reason,
	})
}

// maybeCompletePlan 计划全部阶段试验通过 → tested。
func (s *Service) maybeCompletePlan(ctx context.Context, q store.Querier,
	plan *domain.Plan, requiredStages int, now time.Time) (bool, error) {
	if plan.Status != domain.PlanTesting {
		return false, nil
	}
	tests, err := s.Tests.ListByPlan(ctx, q, plan.ID)
	if err != nil {
		return false, err
	}
	passed := map[int]bool{}
	for _, t := range tests {
		if t.Status == domain.TestPassed {
			passed[t.StageNo] = true
		}
	}
	for stage := 1; stage <= requiredStages; stage++ {
		if !passed[stage] {
			return false, nil
		}
	}
	if err := s.Plans.TransitStatus(ctx, q, plan.ID, plan.Version, domain.PlanTested, domain.FormatTime(now)); err != nil {
		return false, err
	}
	if err := s.audit.Record(ctx, q, audit.Entry{
		At: now, Actor: "system", Action: "plan.tested",
		Entity: "plan", EntityID: plan.PlanNo, Detail: "全部阶段试验通过",
	}); err != nil {
		return false, err
	}
	return true, nil
}
