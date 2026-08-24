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

// TestWithdrawalPermitKeepsPlanID 采气计划签发许可后，许可必须保留所属计划，
// 且能按计划查询到该许可（回归：曾错误指向 planID+1 而无法按计划反查）。
func TestWithdrawalPermitKeepsPlanID(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()

	// scaffold 的井为 dual，可直接申报采气计划。
	start, end := planWindow()
	plan, err := e.svc.SubmitPlan(e.ctx, wellboreID, "PL-W1", domain.PlanWithdrawal, 10, start, end, ruleID)
	e.must(err)
	// 再申报一个不重叠窗口的计划，使其 plan id 恰为 plan.ID+1（仅用于占位真实存在的计划），
	// 让缺陷代码 planID+1 命中一个存在但错误的计划而非外键失败。
	otherStart := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	otherEnd := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	other, err := e.svc.SubmitPlan(e.ctx, wellboreID, "PL-X", domain.PlanInjection, 25, otherStart, otherEnd, ruleID)
	e.must(err)
	if other.ID != plan.ID+1 {
		t.Fatalf("占位计划 id 应为采气计划 id+1（=%d），实际 %d", plan.ID+1, other.ID)
	}

	_, err = e.svc.NeighborCheck(e.ctx, plan.ID, plan.Version)
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	_, err = e.svc.ApplyIsolation(e.ctx, plan.ID, plan.Version, "wellhead_valve", "张三")
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)

	// 采气计划目标压力 10，阶段试验目标需 ≤ 冻结阈值上限（30）。
	e.runStage(plan, 1, 15, 15.0, baseTime.Add(2*time.Hour))
	e.runStage(plan, 2, 25, 25.0, baseTime.Add(3*time.Hour))

	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if plan.Status != domain.PlanTested {
		t.Fatalf("采气计划全部阶段通过后应为 tested，实际 %s", plan.Status)
	}
	if plan.Kind != domain.PlanWithdrawal {
		t.Fatalf("计划类型应为 withdrawal，实际 %s", plan.Kind)
	}

	gaps, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四")
	e.must(err)
	if len(gaps) != 0 {
		t.Fatalf("采气计划复核不应有缺口: %v", gaps)
	}
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)

	permit, err := e.svc.IssuePermit(e.ctx, plan.ID, plan.Version, "PM-W1", "李四",
		baseTime.Add(4*time.Hour), baseTime.AddDate(0, 4, 0))
	e.must(err)

	// 不变量 1：许可必须保留所属计划 ID，而非被改写为 planID+1。
	if permit.PlanID != plan.ID {
		t.Fatalf("采气许可 plan_id 必须保留所属计划 %d，实际 %d（被错误改写）", plan.ID, permit.PlanID)
	}
	// 不变量 2：许可的快照必须指向计划冻结的快照。
	if permit.SnapshotID != plan.FrozenSnapshotID {
		t.Fatalf("采气许可 snapshot_id 必须等于计划冻结快照 %d，实际 %d",
			plan.FrozenSnapshotID, permit.SnapshotID)
	}

	// 不变量 3：按计划查询必须能找到刚签发的许可。
	found, err := e.svc.Permits.GetByPlan(e.ctx, e.db, plan.ID)
	e.must(err)
	if found == nil || found.ID != permit.ID || found.PlanID != plan.ID {
		t.Fatalf("按计划 %d 查询许可应返回刚签发的许可，实际 %+v", plan.ID, found)
	}
	// 被错误指向的占位计划不得挂载本许可。
	mis, err := e.svc.Permits.GetByPlan(e.ctx, e.db, other.ID)
	e.must(err)
	if mis != nil {
		t.Fatalf("占位计划 %d 不应持有采气许可，实际 %+v", other.ID, mis)
	}

	// 按许可 ID 反查详情，plan_id 必须指向当前计划。
	reget, err := e.svc.GetPermit(e.ctx, permit.ID)
	e.must(err)
	if reget.PlanID != plan.ID {
		t.Fatalf("许可详情 plan_id 必须指向当前计划 %d，实际 %d", plan.ID, reget.PlanID)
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
