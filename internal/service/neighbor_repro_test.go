package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// scaffoldTwoWells 搭建同井组的注气井 + 采气井。
// 注气井完成完整资产（套管/结构/传感器 P1 校准/腐蚀证据），以支撑计划推进至 permitted（已批准）。
// 采气井仅完成结构登记，满足计划申报前提。
func (e *testEnv) scaffoldTwoWells() (injWB, wdrWB, ruleID int64) {
	e.t.Helper()
	site, err := e.svc.CreateSite(e.ctx, "S1", "华储一库", "华北")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "一组")
	e.must(err)
	inj, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-INJ", "注气井",
		domain.WellInjection, domain.RiskMedium, 2500)
	e.must(err)
	wdr, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W-WDR", "采气井",
		domain.WellWithdrawal, domain.RiskMedium, 2500)
	e.must(err)
	// 两井均完成结构登记。
	for _, wb := range []*domain.Wellbore{inj, wdr} {
		_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8.05, 0, 2400, "N80")
		e.must(err)
		_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
		e.must(err)
	}
	// 注气井：传感器 P1 校准覆盖计划窗口与压力区间，腐蚀证据。
	sn, err := e.svc.CreateSensor(e.ctx, inj.ID, "P1", "wellhead", 0, 40, 0.5)
	e.must(err)
	start, end := planWindow()
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1,
		baseTime, 365, 0, 40, 5, 30, start, end)
	e.must(err)
	_, err = e.svc.CreateCorrosion(e.ctx, inj.ID, 0, "ultrasonic", 10, baseTime, "RPT-INJ")
	e.must(err)
	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则v1", 30, 5, 2, 40, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv.ID, 1)
	e.must(err)
	return inj.ID, wdr.ID, rv.ID
}

// approvePlan 推进计划至 permitted（已批准）：校核→隔离→两阶段试验→复核→签发。
func (e *testEnv) approvePlan(plan *domain.Plan) *domain.Plan {
	e.t.Helper()
	_, err := e.svc.NeighborCheck(e.ctx, plan.ID, plan.Version)
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	_, err = e.svc.ApplyIsolation(e.ctx, plan.ID, plan.Version, "wellhead_valve", "张三")
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	// 两阶段试验（规则 required_stages=2）。
	e.runStage(plan, 1, 15, 15.0, baseTime.Add(2*time.Hour))
	e.runStage(plan, 2, 25, 25.1, baseTime.Add(3*time.Hour))
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if _, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四"); err != nil {
		e.must(err)
	}
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if _, err := e.svc.IssuePermit(e.ctx, plan.ID, plan.Version, "PM-"+plan.PlanNo, "李四",
		baseTime.Add(4*time.Hour), baseTime.AddDate(0, 4, 0)); err != nil {
		e.must(err)
	}
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if plan.Status != domain.PlanPermitted {
		e.t.Fatalf("计划应推进至 permitted（已批准），实际 %s", plan.Status)
	}
	return plan
}

// TestApprovedReversePlanNotBlocking 复现：注气计划已批准（permitted）后，
// 相邻采气井申报相同时间窗的反向计划，校核应列出该已批准计划为阻断冲突。
func TestApprovedReversePlanNotBlocking(t *testing.T) {
	e := newTestEnv(t)
	injWB, wdrWB, ruleID := e.scaffoldTwoWells()

	start, end := planWindow()
	// 1. 批准注气计划（推进至 permitted）。
	injPlan, err := e.svc.SubmitPlan(e.ctx, injWB, "PL-INJ", domain.PlanInjection,
		25, start, end, ruleID)
	e.must(err)
	injPlan = e.approvePlan(injPlan)

	// 2. 相邻采气井申报相同时间窗的反向计划。
	wdrPlan, err := e.svc.SubmitPlan(e.ctx, wdrWB, "PL-WDR", domain.PlanWithdrawal,
		10, start, end, ruleID)
	e.must(err)

	// 3. 只读冲突查询：已批准的反向计划必须作为阻断冲突出现。
	conflicts, err := e.svc.GetPlanConflicts(e.ctx, wdrPlan.ID)
	e.must(err)
	var blocking int
	for _, c := range conflicts {
		if c.Level == "blocking" {
			blocking++
		}
	}
	if blocking == 0 {
		t.Fatalf("已批准的反向计划应列为阻断冲突，实际冲突: %+v", conflicts)
	}

	// 4. 执行相邻井校核：应因阻断冲突驳回采气计划。
	checked, err := e.svc.NeighborCheck(e.ctx, wdrPlan.ID, wdrPlan.Version)
	e.must(err)
	blocking = 0
	for _, c := range checked {
		if c.Level == "blocking" {
			blocking++
		}
	}
	if blocking == 0 {
		t.Fatalf("校核应列出阻断冲突，实际: %+v", checked)
	}
	wdrPlan, err = e.svc.GetPlan(e.ctx, wdrPlan.ID)
	e.must(err)
	if wdrPlan.Status != domain.PlanRejected {
		t.Fatalf("存在已批准反向计划的采气计划应被驳回，实际 %s", wdrPlan.Status)
	}
}
