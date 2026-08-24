package service

import (
	"strings"
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestFullInjectionChain 完整注采链：建档→登记→校准→基线→申报→校核→隔离
// →分阶段试验→封存→复核→许可签发。
func TestFullInjectionChain(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()

	// 基线压力采集轮次。
	round, err := e.svc.OpenRound(e.ctx, wellboreID, domain.RoundBaseline)
	e.must(err)
	bt, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线阶梯", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, bt.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 14.9, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	seal, err := e.svc.SealTest(e.ctx, bt.ID, bt.Version)
	e.must(err)
	if seal.Test.Status != domain.TestPassed {
		t.Fatalf("基线试验应通过，实际 %s", seal.Test.Status)
	}

	// 计划申报：验证冻结字段与快照。
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-1")
	if plan.Status != domain.PlanIsolated {
		t.Fatalf("计划应为 isolated，实际 %s", plan.Status)
	}
	if plan.FrozenSnapshotID == 0 || plan.FrozenRiskLevel != "medium" ||
		plan.FrozenMinPressure != 5 || plan.FrozenMaxPressure != 30 {
		t.Fatalf("计划冻结字段不完整: %+v", plan)
	}
	if plan.FrozenAt == nil {
		t.Fatal("计划必须记录冻结时间")
	}

	// 两个阶段的试验。
	e.runStage(plan, 1, 15, 15.0, baseTime.Add(2*time.Hour))
	e.runStage(plan, 2, 25, 25.1, baseTime.Add(3*time.Hour))

	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if plan.Status != domain.PlanTested {
		t.Fatalf("全部阶段通过后计划应为 tested，实际 %s", plan.Status)
	}

	// 复核与许可签发。
	gaps, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四")
	e.must(err)
	if len(gaps) != 0 {
		t.Fatalf("复核不应有缺口: %v", gaps)
	}
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	permit, err := e.svc.IssuePermit(e.ctx, plan.ID, plan.Version, "PM-1", "李四",
		baseTime.Add(4*time.Hour), baseTime.AddDate(0, 4, 0))
	e.must(err)
	if permit.Status != domain.PermitIssued {
		t.Fatalf("许可应为 issued，实际 %s", permit.Status)
	}

	// 结构快照保留：manual + plan_freeze 各一份。
	snaps, _, err := e.svc.ListSnapshots(e.ctx, wellboreID, 0, 20)
	e.must(err)
	if len(snaps) < 2 {
		t.Fatalf("应保留至少 2 份结构快照，实际 %d", len(snaps))
	}
}

// TestAnomalyRepairRetestChain 异常→定位→维修→关闭（新轮次+复测）→复测通过→异常关闭。
func TestAnomalyRepairRetestChain(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-2")

	// 阶段1 越限读数（>30MPa 超压）触发异常。
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 35.0, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	seal, err := e.svc.SealTest(e.ctx, test.ID, test.Version)
	e.must(err)
	if len(seal.AnomalyIDs) == 0 {
		t.Fatal("越限读数必须生成异常")
	}
	anomalyID := seal.AnomalyIDs[0]

	// 存在未关闭异常 → 禁止许可签发（即使状态满足也阻断）。
	gaps, err := e.svc.PreconditionGaps(e.ctx, wellboreID)
	e.must(err)
	if len(gaps) == 0 {
		t.Fatal("存在未关闭异常时必须有前置缺口")
	}

	// 定位 → 维修。
	anomaly, err := e.svc.LocateAnomaly(e.ctx, anomalyID, 1, "定位到井口阀门泄漏")
	e.must(err)
	if anomaly.Status != domain.AnomalyLocated {
		t.Fatalf("异常应为 located，实际 %s", anomaly.Status)
	}
	repair, err := e.svc.CreateRepair(e.ctx, anomalyID, anomaly.Version, "更换阀门", "检修一班",
		baseTime.Add(72*time.Hour))
	e.must(err)
	repair, err = e.svc.FinishRepair(e.ctx, repair.ID, repair.Version)
	e.must(err)

	// 关闭维修：创建新轮次与复测试验，旧轮次被取代。
	closed, err := e.svc.CloseRepair(e.ctx, repair.ID, repair.Version, "复测阶梯", 15)
	e.must(err)
	if closed.RetestRound.Reason != domain.RoundPostRepair {
		t.Fatalf("新轮次应为 post_repair，实际 %s", closed.RetestRound.Reason)
	}
	oldRound, err := e.svc.Rounds.GetByID(e.ctx, e.db, anomaly.RoundID)
	e.must(err)
	if oldRound.Status != domain.RoundSuperseded {
		t.Fatalf("旧轮次应被取代，实际 %s", oldRound.Status)
	}

	// 旧证据只读：向被取代轮次的试验写入读数必须拒绝。
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 16, MeasuredAt: baseTime.Add(2 * time.Hour)},
	})
	if err == nil {
		t.Fatal("被取代轮次必须禁止写入读数")
	}

	// 复测采集与封存通过。
	_, err = e.svc.AddReadings(e.ctx, closed.RetestTest.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.0, MeasuredAt: baseTime.Add(5 * time.Hour)},
	})
	e.must(err)
	retestSeal, err := e.svc.SealTest(e.ctx, closed.RetestTest.ID, closed.RetestTest.Version)
	e.must(err)
	if retestSeal.Test.Status != domain.TestPassed {
		t.Fatalf("复测应通过，实际 %s", retestSeal.Test.Status)
	}

	// 异常关闭。
	anomaly, err = e.svc.GetAnomaly(e.ctx, anomalyID)
	e.must(err)
	anomaly, err = e.svc.CloseAnomaly(e.ctx, anomalyID, anomaly.Version)
	e.must(err)
	if anomaly.Status != domain.AnomalyClosed {
		t.Fatalf("异常应为 closed，实际 %s", anomaly.Status)
	}
}

// TestLateReadingNeverOverwritesPermit 迟到数据不得覆盖已签发许可。
func TestLateReadingNeverOverwritesPermit(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-3")
	e.runStage(plan, 1, 15, 15.0, baseTime.Add(time.Hour))
	e.runStage(plan, 2, 25, 25.0, baseTime.Add(2*time.Hour))

	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if _, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四"); err != nil {
		e.must(err)
	}
	plan, _ = e.svc.GetPlan(e.ctx, plan.ID)
	permit, err := e.svc.IssuePermit(e.ctx, plan.ID, plan.Version, "PM-3", "李四",
		baseTime.Add(3*time.Hour), baseTime.AddDate(0, 3, 0))
	e.must(err)

	// 许可签发后到达越限读数：只标记迟到，许可保持不变。
	tests, err := e.svc.Tests.ListByPlan(e.ctx, e.db, plan.ID)
	e.must(err)
	lastTest := tests[len(tests)-1]
	res, err := e.svc.AddReadings(e.ctx, lastTest.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: lastTest.StageNo, PressureMPa: 99.0, MeasuredAt: baseTime.Add(4 * time.Hour)},
	})
	e.must(err)
	if res.Late != 1 {
		t.Fatalf("迟到读数应被标记，实际 late=%d", res.Late)
	}
	after, err := e.svc.GetPermit(e.ctx, permit.ID)
	e.must(err)
	if after.Status != domain.PermitIssued || after.ValidTo != permit.ValidTo {
		t.Fatalf("迟到数据不得改变已签发许可: %+v", after)
	}
	// 异常不得因迟到读数自动重开。
	open, err := e.svc.Anomalies.ListOpenByWellbore(e.ctx, e.db, wellboreID)
	e.must(err)
	if len(open) != 0 {
		t.Fatalf("迟到读数不得触发新异常，实际 %d 个", len(open))
	}
}

// TestPlanRejectedByOpenAnomaly 存在未关闭异常时不得签发许可。
func TestPlanRejectedByOpenAnomaly(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()

	// 第一口井的计划产生异常。
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-4")
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 33.0, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	if _, err := e.svc.SealTest(e.ctx, test.ID, test.Version); err != nil {
		e.must(err)
	}
	// 试验失败 → 计划被驳回；异常未关闭。
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if plan.Status != domain.PlanRejected {
		t.Fatalf("试验失败计划应被驳回，实际 %s", plan.Status)
	}
	open, err := e.svc.Anomalies.ListOpenByWellbore(e.ctx, e.db, wellboreID)
	e.must(err)
	if len(open) == 0 {
		t.Fatal("必须存在未关闭异常")
	}
	// 缺口查询必须报告异常阻断。
	gaps, err := e.svc.PreconditionGaps(e.ctx, wellboreID)
	e.must(err)
	joined := strings.Join(gaps, "；")
	if !strings.Contains(joined, "未关闭异常") {
		t.Fatalf("缺口应包含未关闭异常: %v", gaps)
	}
}

// TestRejectedPlanCannotBeResurrectedByIsolation 被邻井校核驳回的计划是终态，
// 现场登记隔离措施时不得把它恢复到 isolated。
func TestRejectedPlanCannotBeResurrectedByIsolation(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	// 同井组两口井：注气 + 采气（反向注采）。
	wb1, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-INJ", "注气井",
		domain.WellInjection, domain.RiskLow, 1000)
	e.must(err)
	wb2, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-WDR", "采气井",
		domain.WellWithdrawal, domain.RiskLow, 1000)
	e.must(err)
	for _, wb := range []*domain.Wellbore{wb1, wb2} {
		_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8, 0, 900, "N80")
		e.must(err)
		_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
		e.must(err)
		// 各自登记并校准传感器。
		sn, err := e.svc.CreateSensor(e.ctx, wb.ID, "P-"+wb.Code, "wellhead", 0, 40, 0.5)
		e.must(err)
		start, end := planWindow()
		_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1, baseTime, 365, 0, 40, 5, 30, start, end)
		e.must(err)
	}
	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则", 30, 5, 2, 40, 2, 60)
	e.must(err)
	if _, err := e.svc.PublishRule(e.ctx, rv.ID, 1); err != nil {
		e.must(err)
	}
	start, end := planWindow()
	// 先申报并校核注气计划（无冲突，进入 neighbor_checked）。
	p1, err := e.svc.SubmitPlan(e.ctx, wb1.ID, "PL-INJ", domain.PlanInjection, 25, start, end, rv.ID)
	e.must(err)
	if _, err := e.svc.NeighborCheck(e.ctx, p1.ID, p1.Version); err != nil {
		e.must(err)
	}
	// 再申报采气计划：时间窗与注气计划重叠且反向注采 → blocking 冲突 → 被驳回。
	p2, err := e.svc.SubmitPlan(e.ctx, wb2.ID, "PL-WDR", domain.PlanWithdrawal, 10, start, end, rv.ID)
	e.must(err)
	conflicts, err := e.svc.NeighborCheck(e.ctx, p2.ID, p2.Version)
	e.must(err)
	if len(conflicts) == 0 || conflicts[0].Level != "blocking" {
		t.Fatalf("反向注采重叠应为 blocking 冲突: %+v", conflicts)
	}
	p2, err = e.svc.GetPlan(e.ctx, p2.ID)
	e.must(err)
	if p2.Status != domain.PlanRejected {
		t.Fatalf("存在阻断冲突的计划应被驳回，实际 %s", p2.Status)
	}

	// 现场对被驳回的计划登记隔离措施：不得把终态计划恢复到 isolated。
	iso, err := e.svc.ApplyIsolation(e.ctx, p2.ID, p2.Version, "wellhead_valve", "张三")
	if err == nil {
		t.Fatalf("被驳回的计划禁止恢复执行，隔离却成功推进: %+v", iso)
	}
	if domain.CodeOf(err) != domain.CodeStateConflict {
		t.Fatalf("应返回 state_conflict，实际 %v", err)
	}
	// 回滚验证：无隔离记录、计划仍为 rejected、校核结果未被清除。
	active, err := e.svc.Isolations.ActiveByPlan(e.ctx, e.db, p2.ID)
	e.must(err)
	if active != nil {
		t.Fatalf("被驳回计划不得残留隔离记录: %+v", active)
	}
	after, err := e.svc.GetPlan(e.ctx, p2.ID)
	e.must(err)
	if after.Status != domain.PlanRejected {
		t.Fatalf("被驳回计划状态不得改变，实际 %s", after.Status)
	}
	if after.NeighborCheckResult == "" {
		t.Fatal("被驳回计划的校核结果不得被清除")
	}
}
