package service

import (
	"strings"
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestCalibrationBoundaryEqualCovers 校准量程与有效期恰好等于检测计划的
// 起止压力与时间时，边界相等应视为覆盖，复核不得报告校准缺口。
func TestCalibrationBoundaryEqualCovers(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "组")
	e.must(err)
	wb, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W1", "井", domain.WellDual, domain.RiskMedium, 2500)
	e.must(err)
	if _, err := e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8.05, 0, 2400, "N80"); err != nil {
		e.must(err)
	}
	if _, err := e.svc.CompleteStructure(e.ctx, wb.ID, 1); err != nil {
		e.must(err)
	}
	sn, err := e.svc.CreateSensor(e.ctx, wb.ID, "P1", "wellhead", 0, 40, 0.5)
	e.must(err)

	// 计划检测窗口与冻结压力阈值。
	planStart := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	planEnd := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
	frozenMin, frozenMax := 5.0, 30.0

	// 规则阈值与计划窗口一致。
	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则v1", frozenMax, frozenMin, 2, 40, 2, 60)
	e.must(err)
	if _, err := e.svc.PublishRule(e.ctx, rv.ID, 1); err != nil {
		e.must(err)
	}
	if _, err := e.svc.CreateCorrosion(e.ctx, wb.ID, 0, "ultrasonic", 10, baseTime, "RPT-1"); err != nil {
		e.must(err)
	}

	// 现场人员设置的量程与有效期恰好覆盖检测计划：边界相等。
	// calibrated_at == planStart，calib_min/max == frozenMin/Max，
	// 有效期天数恰好使 validTo == planEnd。
	validDays := 29
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1,
		planStart, validDays, frozenMin, frozenMax, frozenMin, frozenMax, planStart, planEnd)
	e.must(err)

	plan := e.submitReadyPlan(wb.ID, rv.ID, "PL-BND")
	// 两个阶段试验全部通过。
	e.runStage(plan, 1, 15, 15.0, planStart.Add(time.Hour))
	e.runStage(plan, 2, 25, 25.0, planStart.Add(2*time.Hour))
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)

	// 复核：边界相等应视为覆盖，不得出现校准缺口。
	gaps, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四")
	e.must(err)
	if len(gaps) != 0 {
		joined := strings.Join(gaps, "；")
		t.Fatalf("校准边界相等应视为覆盖，复核报告缺口: %s", joined)
	}
}
