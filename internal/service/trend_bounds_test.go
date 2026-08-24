package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestGroupPressureTrendIncludesWindowBounds 井组压力趋势查询的时间窗按约定应闭区间包含
// 起点 from 与终点 to 两个边界读数。当查询窗口刚好从一条有效读数的采集时刻开始时，
// 现场人员曾看到曲线缺少起始点——这里复现该失败并锁定修复。
func TestGroupPressureTrendIncludesWindowBounds(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, sensorID, ruleID := e.scaffold()

	// 计划窗口作为查询窗 [start, end]。
	start, end := planWindow()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-T")

	// 两个阶段试验的读数分别精确落在查询窗的起点与终点边界上。
	// 按闭区间约定，from 与 to 两个边界读数都必须出现在结果中。
	e.runStage(plan, 1, 15, 15.0, start) // 起点（边界读数）
	e.runStage(plan, 2, 25, 24.5, end)   // 终点（边界读数）

	// 查询整个 [start, end] 闭区间。
	wb, err := e.svc.Wellbores.GetByID(e.ctx, e.db, wellboreID)
	e.must(err)
	trend, err := e.svc.GroupPressureTrend(e.ctx, wb.GroupID, start, end)
	e.must(err)

	if len(trend) != 1 {
		t.Fatalf("应返回 1 个井筒趋势，实际 %d", len(trend))
	}
	wt := trend[0]
	if len(wt.Sensors) != 1 {
		t.Fatalf("应返回 1 个传感器序列，实际 %d", len(wt.Sensors))
	}
	st := wt.Sensors[0]
	if st.SensorID != sensorID {
		t.Fatalf("传感器 id 不匹配: got %d want %d", st.SensorID, sensorID)
	}
	if len(st.Points) != 2 {
		t.Fatalf("闭区间应返回起点/终点共 2 个边界读数，实际 %d 个：%v",
			len(st.Points), st.Points)
	}
	// 起点边界必须存在。
	if !st.Points[0].MeasuredAt.Equal(start) {
		t.Fatalf("起点边界读数缺失或顺序错乱: got %v want %v",
			st.Points[0].MeasuredAt, start)
	}
	// 终点边界必须存在。
	if !st.Points[len(st.Points)-1].MeasuredAt.Equal(end) {
		t.Fatalf("终点边界读数缺失或顺序错乱: got %v want %v",
			st.Points[len(st.Points)-1].MeasuredAt, end)
	}
}

// TestGroupPressureTrendExcludesOutsideWindow 确认修复为闭区间后，窗口外的读数仍被正确排除，
// 相关查询流程（边界包含、区间外排除）保持正确。
func TestGroupPressureTrendExcludesOutsideWindow(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()

	start, end := planWindow()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-T")

	// 一条落在窗口之前的读数、一条落在窗口内、一条落在窗口之后。
	before := start.Add(-time.Hour)
	inside := start.Add(10 * 24 * time.Hour)
	after := end.Add(time.Hour)

	// 第 1 阶段（目标 15，偏差上限 2）：含窗口前与窗口内两条读数，压力均在容差内。
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test1, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test1.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 14.0, MeasuredAt: before},
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.0, MeasuredAt: inside},
	})
	e.must(err)
	_, err = e.svc.SealTest(e.ctx, test1.ID, test1.Version)
	e.must(err)
	// 第 2 阶段（目标 25）：含窗口后一条读数。
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test2, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 2, "阶段2", 25)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test2.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 2, PressureMPa: 25.0, MeasuredAt: after},
	})
	e.must(err)
	_, err = e.svc.SealTest(e.ctx, test2.ID, test2.Version)
	e.must(err)

	wb, err := e.svc.Wellbores.GetByID(e.ctx, e.db, wellboreID)
	e.must(err)
	trend, err := e.svc.GroupPressureTrend(e.ctx, wb.GroupID, start, end)
	e.must(err)
	if len(trend) != 1 {
		t.Fatalf("应返回 1 个井筒趋势，实际 %d", len(trend))
	}
	pts := trend[0].Sensors[0].Points
	if len(pts) != 1 {
		t.Fatalf("窗口内应仅返回 1 条读数（起点/终点之间），实际 %d：%v", len(pts), pts)
	}
	if !pts[0].MeasuredAt.Equal(inside) {
		t.Fatalf("窗口内读数不匹配: got %v want %v", pts[0].MeasuredAt, inside)
	}
}
