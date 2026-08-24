package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestGroupPressureTrend_SeparatesSensors 复现井组压力趋势把同一井筒的
// 井口与环空两组读数合并进同一条传感器序列（另一条序列为空）的缺陷。
// 趋势应按传感器分别聚合：两个传感器各得一条独立序列。
func TestGroupPressureTrend_SeparatesSensors(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, sensorID, _ := e.scaffold()

	// 追加环空传感器 P2 并校准至在役。
	sn2, err := e.svc.CreateSensor(e.ctx, wellboreID, "P2", "annulus", 0, 40, 1.0)
	e.must(err)
	_, err = e.svc.CalibrateSensor(e.ctx, sn2.ID, 1,
		baseTime, 365, 0, 40, 5, 30,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	e.must(err)

	// 基线轮次 + 阶段试验，井口与环空各上报一条相近时刻的读数。
	round, err := e.svc.OpenRound(e.ctx, wellboreID, domain.RoundBaseline)
	e.must(err)
	test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线阶梯", 15)
	e.must(err)
	at := baseTime.Add(time.Hour)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 14.9, MeasuredAt: at},
		{SensorCode: "P2", StageNo: 1, PressureMPa: 12.0, MeasuredAt: at},
	})
	e.must(err)

	wb, err := e.svc.GetWellbore(e.ctx, wellboreID)
	e.must(err)
	trend, err := e.svc.GroupPressureTrend(e.ctx, wb.GroupID, baseTime, baseTime.Add(2*time.Hour))
	e.must(err)

	if len(trend) != 1 {
		t.Fatalf("井组应有 1 个井筒趋势，实际 %d", len(trend))
	}
	wt := trend[0]
	if len(wt.Sensors) != 2 {
		t.Fatalf("井筒应有 2 条传感器序列（井口+环空），实际 %d", len(wt.Sensors))
	}
	// 各序列恰好各含一条读数，且压力值各自独立、互不串并。
	byID := map[int64][]TrendPoint{}
	for _, s := range wt.Sensors {
		byID[s.SensorID] = s.Points
	}
	if len(byID[sensorID]) != 1 || byID[sensorID][0].PressureMPa != 14.9 {
		t.Fatalf("井口传感器序列应仅含 14.9 一点，实际 %v", byID[sensorID])
	}
	if len(byID[sn2.ID]) != 1 || byID[sn2.ID][0].PressureMPa != 12.0 {
		t.Fatalf("环空传感器序列应仅含 12.0 一点，实际 %v", byID[sn2.ID])
	}
}
