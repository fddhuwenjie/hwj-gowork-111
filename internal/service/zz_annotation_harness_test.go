package service

import (
	"testing"
	"time"
)

func TestCalibrationWindowIsRequired(t *testing.T) {
	e := newTestEnv(t)
	wb, _, ruleID := e.scaffold()
	_, err := e.db.Exec("UPDATE pressure_sensor SET calibrated_at=?, calibration_valid_days=1, status='active' WHERE wellbore_id=?", baseTime.Format("2006-01-02T15:04:05Z"), wb)
	e.must(err)
	start, end := planWindow()
	_, err = e.svc.SubmitPlan(e.ctx, wb, "CAL-WINDOW", "injection", 20, start, end, ruleID)
	e.must(err)
	gaps, err := e.svc.PreconditionGaps(e.ctx, wb)
	e.must(err)
	found := false
	for _, gap := range gaps {
		if gap == "计划 CAL-WINDOW: 传感器 P1 校准未覆盖计划检测区间" {
			found = true
		}
	}
	if !found {
		t.Fatalf("过期校准未形成计划缺口: %v", gaps)
	}
}

func TestAnnotationControlCalibrationCoversWindow(t *testing.T) {
	e := newTestEnv(t)
	wb, _, ruleID := e.scaffold()
	start, end := planWindow()
	_, err := e.svc.SubmitPlan(e.ctx, wb, "CAL-CONTROL", "injection", 20, start, end, ruleID)
	e.must(err)
	gaps, err := e.svc.PreconditionGaps(e.ctx, wb)
	e.must(err)
	for _, gap := range gaps {
		if gap == "计划 CAL-CONTROL: 传感器 P1 校准未覆盖计划检测区间" {
			t.Fatalf("有效校准不应产生时间窗缺口: %v", gaps)
		}
	}
	_ = time.Second
}
