package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
	"gasstorage/internal/jobs"
)

func scanLateAnomalies(t *testing.T, secondSensor bool) int {
	t.Helper()
	e := newTestEnv(t)
	wb, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wb, ruleID, "LATE-STAGES")
	testIDs := make([]int64, 0, 2)
	for stage := 1; stage <= 2; stage++ {
		plan, _ = e.svc.GetPlan(e.ctx, plan.ID)
		test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, stage, "阶段", 15)
		e.must(err)
		_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{{SensorCode: "P1", StageNo: stage, PressureMPa: 15, MeasuredAt: baseTime.Add(time.Duration(stage) * time.Hour)}})
		e.must(err)
		_, err = e.svc.SealTest(e.ctx, test.ID, test.Version)
		e.must(err)
		testIDs = append(testIDs, test.ID)
	}
	if secondSensor {
		sensor, err := e.svc.CreateSensor(e.ctx, wb, "P2", "tubing", 0, 40, .5)
		e.must(err)
		_, err = e.svc.CalibrateSensor(e.ctx, sensor.ID, sensor.Version, baseTime, 365, 0, 40, 5, 30, baseTime, baseTime.AddDate(0, 4, 0))
		e.must(err)
	}
	for index, testID := range testIDs {
		code := "P1"
		if secondSensor && index == 1 {
			code = "P2"
		}
		_, err := e.svc.AddReadings(e.ctx, testID, []domain.ReadingInput{{SensorCode: code, StageNo: index + 1, PressureMPa: 99, MeasuredAt: baseTime.Add(time.Duration(index+10) * time.Hour)}})
		e.must(err)
	}
	tx, err := e.db.BeginTx(e.ctx, nil)
	e.must(err)
	e.must(jobs.NewScanners(e.clk, 7).AnomalyScan(e.ctx, tx))
	e.must(tx.Commit())
	open, err := e.svc.Anomalies.ListOpenByWellbore(e.ctx, e.db, wb)
	e.must(err)
	return len(open)
}

func TestLateReadingsKeepStageEvidence(t *testing.T) {
	if count := scanLateAnomalies(t, false); count != 2 {
		t.Fatalf("两个试验的迟到越限证据应分别保留，实际 %d", count)
	}
}

func TestAnnotationControlLateReadingsDifferentSensors(t *testing.T) {
	if count := scanLateAnomalies(t, true); count != 2 {
		t.Fatalf("不同传感器的迟到越限证据应分别保留，实际 %d", count)
	}
}
