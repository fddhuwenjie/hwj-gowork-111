package service

import (
	"strings"
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestPreconditionRejectsExpiredCalibrationBeforePlanStart 复现并固化用户报告的缺陷：
// 传感器量程满足计划要求，但校准有效期在计划开始前已经结束；
// 前置条件复核必须提示校准失效（缺口），并因此禁止许可签发。
//
// 背景：CalibrationCovers 的旧实现时间判定为永真式（validTo 总 >= CalibratedAt），
// 且复核调用点把计划窗口起点向后挪了一天（PlannedStart+1d），导致这类失效被放行，
// 计划得以继续直至许可签发。修复后两者均须阻断。
func TestPreconditionRejectsExpiredCalibrationBeforePlanStart(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	wb, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W1", "井",
		domain.WellDual, domain.RiskMedium, 2500)
	e.must(err)
	_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8.05, 0, 2400, "N80")
	e.must(err)
	_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
	e.must(err)

	// 传感器量程覆盖计划区间 [5,30]，但校准有效期在计划开始前结束。
	// calibrated_at=2026-06-01, valid_days=60 → 有效至 2026-07-31，早于计划 2026-09-01。
	// Calibrate 校验申报的检测区间 [intervalStart, intervalEnd] 必须被有效期覆盖，
	// 这里申报区间落在有效期内，因此注册成功；而计划窗口 [09-01, 09-30] 不在有效期内，
	// 必须由前置条件复核捕获。
	sn, err := e.svc.CreateSensor(e.ctx, wb.ID, "P1", "wellhead", 0, 40, 0.5)
	e.must(err)
	calAt := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1, calAt, 60,
		0, 40, 5, 30,
		time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 7, 31, 0, 0, 0, 0, time.UTC))
	e.must(err)

	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则v1", 30, 5, 2, 40, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv.ID, 1)
	e.must(err)
	_, err = e.svc.CreateCorrosion(e.ctx, wb.ID, 0, "ultrasonic", 10, calAt, "RPT-1")
	e.must(err)

	// 计划窗口 [2026-09-01, 2026-09-30]，传感器校准在 2026-07-31 已失效。
	plan := e.submitReadyPlan(wb.ID, rv.ID, "PL-EXP")
	// 两阶段试验通过（读数与目标匹配，不越限）。
	e.runStage(plan, 1, 15, 15.0, time.Date(2026, 9, 1, 1, 0, 0, 0, time.UTC))
	e.runStage(plan, 2, 25, 25.0, time.Date(2026, 9, 1, 2, 0, 0, 0, time.UTC))

	// 两阶段试验封存后计划迁移为 tested，version 已递增，刷新最新版本号。
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)

	// 复核必须报告校准失效缺口（而非 0 项缺口放行）。
	gaps, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四")
	e.must(err)
	joined := strings.Join(gaps, "；")
	if len(gaps) == 0 {
		t.Fatal("校准有效期在计划开始前已结束，复核必须报告缺口，实际无缺口")
	}
	if !strings.Contains(joined, "校准未覆盖计划检测区间") {
		t.Fatalf("复核缺口应提示校准未覆盖计划检测区间，实际 %q", joined)
	}

	// 复核被驳回，禁止签发许可。
	plan, _ = e.svc.GetPlan(e.ctx, plan.ID)
	if plan.Status != domain.PlanRejected {
		t.Fatalf("校准失效的计划应被驳回为 rejected，实际 %s", plan.Status)
	}
	// 许可签发必须因前置缺口失败（不落库）。
	_, err = e.svc.IssuePermit(e.ctx, plan.ID, plan.Version, "PM-EXP", "李四",
		time.Date(2026, 9, 5, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	if err == nil {
		t.Fatal("校准失效时禁止签发许可")
	}
}
