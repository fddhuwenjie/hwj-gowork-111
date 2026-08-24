package domain

import (
	"testing"
	"time"
)

// TestCalibrationCoversPressureAndTimeWindow 校准覆盖判定必须同时校验压力区间与完整时间窗。
// 这是前置条件复核（ReviewPlan/IssuePermit）对在役传感器的实时复检：即使传感器状态仍为
// active（后台到期扫描尚未标记 expired），只要校准有效期未覆盖计划检测时间窗，就必须判
// 定为未覆盖，从而阻断计划。
func TestCalibrationCoversPressureAndTimeWindow(t *testing.T) {
	planStart := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	planEnd := time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)

	mk := func(at time.Time, days int, cmin, cmax float64) *Sensor {
		return &Sensor{
			Status: SensorActive, CalibratedAt: &at,
			CalibrationValidDays: days, CalibMinMPa: cmin, CalibMaxMPa: cmax,
		}
	}

	// 1) 量程满足但校准有效期在计划开始前已结束 → 必须未覆盖（用户报告的失败场景）。
	expired := mk(time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), 60, 0, 40) // 有效至 2026-07-31
	if expired.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("校准有效期在计划开始前已结束，必须判定为未覆盖")
	}

	// 2) 校准晚于计划开始（起点侧缺口）→ 必须未覆盖。
	lateStart := mk(time.Date(2026, 9, 2, 0, 0, 0, 0, time.UTC), 365, 0, 40)
	if lateStart.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("校准生效晚于计划开始，必须判定为未覆盖")
	}

	// 3) 校准有效期未覆盖计划结束 → 必须未覆盖。
	shortTail := mk(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), 30, 0, 40) // 有效至 2026-08-31
	if shortTail.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("校准有效期未覆盖计划结束，必须判定为未覆盖")
	}

	// 4) 量程未覆盖压力区间 → 必须未覆盖。
	narrowRange := mk(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), 365, 10, 20)
	if narrowRange.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("校准量程未覆盖压力区间，必须判定为未覆盖")
	}

	// 5) 压力与完整时间窗均覆盖 → 覆盖（边界含端点）。
	bound := mk(planStart, 30, 0, 40) // 有效期 [planStart, planEnd]
	if !bound.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("压力与时间窗（含端点）均覆盖时必须判定为覆盖")
	}

	// 6) 非在役/未校准 → 未覆盖。
	off := mk(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC), 365, 0, 40)
	off.Status = SensorExpired
	if off.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("非在役传感器必须判定为未覆盖")
	}
	uncal := &Sensor{Status: SensorPending}
	if uncal.CalibrationCovers(5, 30, planStart, planEnd) {
		t.Fatal("未校准传感器必须判定为未覆盖")
	}
}
