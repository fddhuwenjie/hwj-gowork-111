package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestGroupTrendIncludesLateReading 井组趋势应完整展示时间窗内的全部历史读数，
// 包括压力试验封存后补传的迟到读数（is_late=true，携带真实测量时间）。
func TestGroupTrendIncludesLateReading(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-T")
	// 读数测量时间落在趋势查询时间窗内。
	from, to := planWindow()
	stage1 := from.Add(time.Hour) // 2026-09-01T01:00:00Z
	e.runStage(plan, 1, 15, 15.0, stage1)

	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	// 封存后补传一条带原始测量时间的读数（落在同一时间窗内），
	// 此时试验已封存 → 标记 is_late=true。
	tests, err := e.svc.Tests.ListByPlan(e.ctx, e.db, plan.ID)
	e.must(err)
	t1 := tests[0]
	lateMeasuredAt := stage1.Add(30 * time.Minute)
	res, err := e.svc.AddReadings(e.ctx, t1.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: t1.StageNo, PressureMPa: 15.5, MeasuredAt: lateMeasuredAt},
	})
	e.must(err)
	if res.Late != 1 {
		t.Fatalf("封存后补传读数应标记迟到，实际 late=%d", res.Late)
	}

	// 单项读数列表可以查到这条迟到读数。
	list, _, err := e.svc.ListReadings(e.ctx, t1.ID, 0, 100)
	e.must(err)
	var sawLate bool
	for _, rd := range list {
		if rd.IsLate && rd.MeasuredAt.Equal(lateMeasuredAt) {
			sawLate = true
		}
	}
	if !sawLate {
		t.Fatal("单项读数列表应能查到迟到读数")
	}

	// 井组趋势也应包含该时间点，曲线不得少一段。
	trend, err := e.svc.GroupPressureTrend(e.ctx, 1, from, to)
	e.must(err)
	if len(trend) != 1 {
		t.Fatalf("趋势应返回 1 个井筒，实际 %d", len(trend))
	}
	wt := trend[0]
	if len(wt.Sensors) != 1 {
		t.Fatalf("趋势应返回 1 个传感器，实际 %d", len(wt.Sensors))
	}
	pts := wt.Sensors[0].Points
	var hasLate bool
	for _, p := range pts {
		if p.MeasuredAt.Equal(lateMeasuredAt) {
			hasLate = true
		}
	}
	if !hasLate {
		t.Fatalf("井组趋势应包含封存后补传的迟到读数时间点，实际点数=%d：%+v", len(pts), pts)
	}
	// 两条读数都应在趋势中，按时间升序。
	if len(pts) != 2 {
		t.Fatalf("趋势应包含 2 个点（原读数 + 补传），实际 %d", len(pts))
	}
	if !pts[0].MeasuredAt.Before(pts[1].MeasuredAt) {
		t.Fatalf("趋势点应按时间升序：%+v", pts)
	}
}
