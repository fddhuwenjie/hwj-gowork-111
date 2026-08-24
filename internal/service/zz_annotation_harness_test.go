package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

func trendSensorGroups(t *testing.T, includeSecond bool) int {
	t.Helper()
	e := newTestEnv(t)
	wb, _, _ := e.scaffold()
	if includeSecond {
		sensor, err := e.svc.CreateSensor(e.ctx, wb, "P2", "tubing", 0, 40, .5)
		e.must(err)
		_, err = e.svc.CalibrateSensor(e.ctx, sensor.ID, sensor.Version, baseTime, 365, 0, 40, 5, 30, baseTime, baseTime.AddDate(0, 4, 0))
		e.must(err)
	}
	round, err := e.svc.OpenRound(e.ctx, wb, domain.RoundBaseline)
	e.must(err)
	test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线", 15)
	e.must(err)
	inputs := []domain.ReadingInput{{SensorCode: "P1", StageNo: 1, PressureMPa: 10, MeasuredAt: baseTime}}
	if includeSecond {
		inputs = append(inputs, domain.ReadingInput{SensorCode: "P2", StageNo: 1, PressureMPa: 11, MeasuredAt: baseTime.Add(time.Minute)})
	}
	_, err = e.svc.AddReadings(e.ctx, test.ID, inputs)
	e.must(err)
	got, err := e.svc.GroupPressureTrend(e.ctx, 1, baseTime.Add(-time.Hour), baseTime.Add(time.Hour))
	e.must(err)
	if len(got) == 0 {
		return 0
	}
	return len(got[0].Sensors)
}

func TestTrendSeparatesSensors(t *testing.T) {
	if count := trendSensorGroups(t, true); count != 2 {
		t.Fatalf("两个传感器应形成独立序列，实际 %d", count)
	}
}

func TestAnnotationControlSingleSensorTrend(t *testing.T) {
	if count := trendSensorGroups(t, false); count != 1 {
		t.Fatalf("单个传感器应形成一个序列，实际 %d", count)
	}
}
