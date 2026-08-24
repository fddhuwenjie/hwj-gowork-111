package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestPressureTrendGroupsBySensor 井组压力趋势必须按传感器独立聚合：
// 同时登记的井口传感器与油管传感器，各自读数不得交叉到同一序列，
// 否则现场无法分别判断每个传感器的压力变化。
func TestPressureTrendGroupsBySensor(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, sensorP1, _ := e.scaffold()

	// 追加油管传感器 P2 并完成校准（与 P1 同井筒，状态为在役）。
	sn2, err := e.svc.CreateSensor(e.ctx, wellboreID, "P2", "tubing", 0, 40, 0.5)
	e.must(err)
	_, err = e.svc.CalibrateSensor(e.ctx, sn2.ID, 1,
		baseTime, 365, 0, 40, 5, 30,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	e.must(err)

	// 基线轮次 + 阶段1试验：两个传感器各自上报两条读数。
	round, err := e.svc.OpenRound(e.ctx, wellboreID, domain.RoundBaseline)
	e.must(err)
	test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线阶梯", 15)
	e.must(err)
	t1 := baseTime.Add(1 * time.Hour)
	t2 := baseTime.Add(2 * time.Hour)
	t3 := baseTime.Add(3 * time.Hour)
	t4 := baseTime.Add(4 * time.Hour)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.0, MeasuredAt: t1},
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.5, MeasuredAt: t2},
		{SensorCode: "P2", StageNo: 1, PressureMPa: 20.0, MeasuredAt: t3},
		{SensorCode: "P2", StageNo: 1, PressureMPa: 20.5, MeasuredAt: t4},
	})
	e.must(err)

	// 查询井组压力趋势（时间窗覆盖全部读数）。
	wb, err := e.svc.GetWellbore(e.ctx, wellboreID)
	e.must(err)
	trend, err := e.svc.GroupPressureTrend(e.ctx, wb.GroupID, baseTime, baseTime.Add(24*time.Hour))
	e.must(err)
	if len(trend) != 1 {
		t.Fatalf("应返回 1 个井筒趋势，实际 %d", len(trend))
	}
	wt := trend[0]
	if len(wt.Sensors) != 2 {
		t.Fatalf("应按传感器返回 2 条独立序列，实际 %d 条", len(wt.Sensors))
	}

	// 每条序列只含该传感器自身的读数，按阶段与时间有序，不得交叉。
	byID := map[int64][]TrendPoint{}
	for _, st := range wt.Sensors {
		byID[st.SensorID] = st.Points
	}
	p1Pts := byID[sensorP1]
	if len(p1Pts) != 2 || p1Pts[0].PressureMPa != 15.0 || p1Pts[1].PressureMPa != 15.5 {
		t.Fatalf("井口传感器 P1 序列应为 [15.0, 15.5]，实际 %+v", p1Pts)
	}
	p2Pts := byID[sn2.ID]
	if len(p2Pts) != 2 || p2Pts[0].PressureMPa != 20.0 || p2Pts[1].PressureMPa != 20.5 {
		t.Fatalf("油管传感器 P2 序列应为 [20.0, 20.5]，实际 %+v", p2Pts)
	}
}
