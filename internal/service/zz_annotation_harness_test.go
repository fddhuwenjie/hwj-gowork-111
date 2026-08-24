package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

func TestReadingRejectsForeignSensor(t *testing.T) {
	e := newTestEnv(t)
	wb, _, _ := e.scaffold()
	site, err := e.svc.CreateSite(e.ctx, "FOREIGN-S", "异井库", "")
	e.must(err)
	group, err := e.svc.CreateGroup(e.ctx, site.ID, "FOREIGN-G", "异井组")
	e.must(err)
	foreign, err := e.svc.CreateWellbore(e.ctx, group.ID, "FOREIGN-W", "异井", domain.WellInjection, domain.RiskLow, 1000)
	e.must(err)
	_, err = e.svc.AddCasing(e.ctx, foreign.ID, 1, "套管", 177, 8, 0, 900, "N80")
	e.must(err)
	_, err = e.svc.CompleteStructure(e.ctx, foreign.ID, 1)
	e.must(err)
	sensor, err := e.svc.CreateSensor(e.ctx, foreign.ID, "FOREIGN-P", "wellhead", 0, 40, .5)
	e.must(err)
	_, err = e.svc.CalibrateSensor(e.ctx, sensor.ID, sensor.Version, baseTime, 365, 0, 40, 5, 30, baseTime, baseTime.Add(24*time.Hour))
	e.must(err)
	round, err := e.svc.OpenRound(e.ctx, wb, domain.RoundBaseline)
	e.must(err)
	test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{{SensorCode: "FOREIGN-P", StageNo: 1, PressureMPa: 10, MeasuredAt: baseTime}})
	if err == nil {
		t.Fatal("异井在役传感器的读数被当前轮次接受")
	}
}

func TestAnnotationControlReadingRejectsWrongStage(t *testing.T) {
	e := newTestEnv(t)
	wb, _, _ := e.scaffold()
	round, err := e.svc.OpenRound(e.ctx, wb, domain.RoundBaseline)
	e.must(err)
	test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{{SensorCode: "P1", StageNo: 2, PressureMPa: 10, MeasuredAt: baseTime}})
	if err == nil {
		t.Fatal("阶段号不一致的读数应被拒绝")
	}
}
