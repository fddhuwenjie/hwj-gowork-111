package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestCalibrationMustCoverInterval 校准必须覆盖整个检测区间。
func TestCalibrationMustCoverInterval(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	wb, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W1", "井", domain.WellDual, domain.RiskLow, 1000)
	e.must(err)
	sn, err := e.svc.CreateSensor(e.ctx, wb.ID, "P1", "wellhead", 0, 50, 0.5)
	e.must(err)
	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)

	// 量程不覆盖检测压力区间 → 拒绝。
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1, baseTime, 365, 10, 20, 5, 30, start, end)
	if err == nil {
		t.Fatal("校准量程未覆盖检测区间时必须拒绝")
	}
	// 有效期不覆盖检测时间区间 → 拒绝。
	sn2, err := e.svc.CreateSensor(e.ctx, wb.ID, "P2", "tubing", 0, 50, 0.5)
	e.must(err)
	_, err = e.svc.CalibrateSensor(e.ctx, sn2.ID, 1, baseTime, 10, 0, 40, 5, 30, start, end)
	if err == nil {
		t.Fatal("校准有效期未覆盖检测区间时必须拒绝")
	}
	// 完整覆盖 → 通过。
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1, baseTime, 365, 0, 40, 5, 30, start, end)
	e.must(err)
}

// TestSensorQualificationForReadings 传感器资格：未校准/过期传感器读数被拒。
func TestSensorQualificationForReadings(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	// 新增一个未校准传感器。
	if _, err := e.svc.CreateSensor(e.ctx, wellboreID, "P-RAW", "annulus", 0, 40, 1); err != nil {
		e.must(err)
	}
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-Q")
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P-RAW", StageNo: 1, PressureMPa: 15, MeasuredAt: baseTime.Add(time.Hour)},
	})
	if err == nil {
		t.Fatal("无资格传感器读数必须被拒绝")
	}
}

// TestReadingTimeBoundary 压力时间边界：乱序读数导致封存缺口。
func TestReadingTimeBoundary(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-B")
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	// 先报较晚报点，再报较早测点（seq 递增但 measured_at 倒退）。
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.0, MeasuredAt: baseTime.Add(2 * time.Hour)},
	})
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.1, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	seal, err := e.svc.SealTest(e.ctx, test.ID, test.Version)
	e.must(err)
	if seal.Test.Status != domain.TestGap {
		t.Fatalf("乱序读数封存应标记缺口，实际 %s", seal.Test.Status)
	}
	if len(seal.Gaps) == 0 {
		t.Fatal("应返回缺口明细")
	}
}

// TestStageMismatchRejected 读数阶段必须与试验阶段一致。
func TestStageMismatchRejected(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-M")
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 2, PressureMPa: 15, MeasuredAt: baseTime.Add(time.Hour)},
	})
	if err == nil {
		t.Fatal("阶段不一致的读数必须拒绝")
	}
}

// TestDomainCheckStageCompleteness 领域层阶段完整性纯函数测试。
func TestDomainCheckStageCompleteness(t *testing.T) {
	readings := []domain.PressureReading{
		{SensorID: 1, StageNo: 1, MeasuredAt: baseTime},
		{SensorID: 1, StageNo: 1, MeasuredAt: baseTime.Add(time.Minute)},
	}
	if gaps := domain.CheckStageCompleteness([]int64{1}, 1, readings); len(gaps) != 0 {
		t.Fatalf("完整读数不应有缺口: %v", gaps)
	}
	if gaps := domain.CheckStageCompleteness([]int64{1, 2}, 1, readings); len(gaps) == 0 {
		t.Fatal("缺少传感器 2 读数应有缺口")
	}
	disordered := []domain.PressureReading{
		{SensorID: 1, StageNo: 1, MeasuredAt: baseTime.Add(time.Minute)},
		{SensorID: 1, StageNo: 1, MeasuredAt: baseTime},
	}
	if gaps := domain.CheckStageCompleteness([]int64{1}, 1, disordered); len(gaps) == 0 {
		t.Fatal("乱序读数应有缺口")
	}
	// 时间边界：相同 measured_at 不算乱序（相等允许）。
	equal := []domain.PressureReading{
		{SensorID: 1, StageNo: 1, MeasuredAt: baseTime},
		{SensorID: 1, StageNo: 1, MeasuredAt: baseTime},
	}
	if gaps := domain.CheckStageCompleteness([]int64{1}, 1, equal); len(gaps) != 0 {
		t.Fatalf("相同时间戳不应判为乱序: %v", gaps)
	}
}

// TestNeighborConflict 相邻井计划冲突校核。
func TestNeighborConflict(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	// 两口井：注气 + 采气。
	wb1, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-INJ", "注气井", domain.WellInjection, domain.RiskLow, 1000)
	e.must(err)
	wb2, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-WDR", "采气井", domain.WellWithdrawal, domain.RiskLow, 1000)
	e.must(err)
	for _, wb := range []*domain.Wellbore{wb1, wb2} {
		_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8, 0, 900, "N80")
		e.must(err)
		_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
		e.must(err)
	}
	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则", 30, 5, 2, 40, 2, 60)
	e.must(err)
	if _, err := e.svc.PublishRule(e.ctx, rv.ID, 1); err != nil {
		e.must(err)
	}
	start, end := planWindow()
	p1, err := e.svc.SubmitPlan(e.ctx, wb1.ID, "PL-INJ", domain.PlanInjection, 25, start, end, rv.ID)
	e.must(err)
	// 反向注采重叠 → blocking 冲突，计划被驳回。
	conflicts, err := e.svc.NeighborCheck(e.ctx, p1.ID, p1.Version)
	e.must(err)
	if len(conflicts) != 0 {
		t.Fatalf("首个计划不应有冲突: %v", conflicts)
	}
	p2, err := e.svc.SubmitPlan(e.ctx, wb2.ID, "PL-WDR", domain.PlanWithdrawal, 10, start, end, rv.ID)
	e.must(err)
	conflicts, err = e.svc.NeighborCheck(e.ctx, p2.ID, p2.Version)
	e.must(err)
	if len(conflicts) == 0 || conflicts[0].Level != "blocking" {
		t.Fatalf("反向注采重叠应为 blocking 冲突: %+v", conflicts)
	}
	p2, err = e.svc.GetPlan(e.ctx, p2.ID)
	e.must(err)
	if p2.Status != domain.PlanRejected {
		t.Fatalf("存在阻断冲突的计划应被驳回，实际 %s", p2.Status)
	}
}

// TestNeighborWarningNotBlocking 同向计划时间窗重叠应保留为 warning 提示并允许继续处理，而非被驳回。
func TestNeighborWarningNotBlocking(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	// 两口同向（注气）井。
	wb1, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-INJ1", "注气井一", domain.WellInjection, domain.RiskLow, 1000)
	e.must(err)
	wb2, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-INJ2", "注气井二", domain.WellInjection, domain.RiskLow, 1000)
	e.must(err)
	for _, wb := range []*domain.Wellbore{wb1, wb2} {
		_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8, 0, 900, "N80")
		e.must(err)
		_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
		e.must(err)
	}
	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则", 30, 5, 2, 40, 2, 60)
	e.must(err)
	if _, err := e.svc.PublishRule(e.ctx, rv.ID, 1); err != nil {
		e.must(err)
	}
	start, end := planWindow()
	p1, err := e.svc.SubmitPlan(e.ctx, wb1.ID, "PL-INJ1", domain.PlanInjection, 25, start, end, rv.ID)
	e.must(err)
	if _, err := e.svc.NeighborCheck(e.ctx, p1.ID, p1.Version); err != nil {
		e.must(err)
	}
	// 第二个同向计划，与 p1 时间窗重叠 → 应为 warning 提示，计划进入 neighbor_checked。
	p2, err := e.svc.SubmitPlan(e.ctx, wb2.ID, "PL-INJ2", domain.PlanInjection, 20, start, end, rv.ID)
	e.must(err)
	conflicts, err := e.svc.NeighborCheck(e.ctx, p2.ID, p2.Version)
	e.must(err)
	if len(conflicts) == 0 || conflicts[0].Level != "warning" {
		t.Fatalf("同向重叠应为 warning 提示: %+v", conflicts)
	}
	p2, err = e.svc.GetPlan(e.ctx, p2.ID)
	e.must(err)
	if p2.Status != domain.PlanNeighborChecked {
		t.Fatalf("同向重叠应保留为提示并继续，应进入 neighbor_checked，实际 %s", p2.Status)
	}
	// warning 提示应被持久化到校核结果，供后续环节查阅。
	if p2.NeighborCheckResult == "" {
		t.Fatal("校核结果应持久化 warning 冲突条目")
	}
}
