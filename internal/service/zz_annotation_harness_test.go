package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

func annotationSecondReadyWell(t *testing.T, e *testEnv, groupID, ruleID int64) int64 {
	t.Helper()
	w, err := e.svc.CreateWellbore(e.ctx, groupID, "W2", "二井",
		domain.WellDual, domain.RiskMedium, 2600)
	e.must(err)
	_, err = e.svc.AddCasing(e.ctx, w.ID, 1, "生产套管", 177.8, 8.05, 0, 2450, "N80")
	e.must(err)
	_, err = e.svc.CompleteStructure(e.ctx, w.ID, w.Version)
	e.must(err)
	sensor, err := e.svc.CreateSensor(e.ctx, w.ID, "P2", "wellhead", 0, 40, 0.5)
	e.must(err)
	_, err = e.svc.CalibrateSensor(e.ctx, sensor.ID, sensor.Version,
		baseTime, 365, 0, 40, 5, 30,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	e.must(err)
	_, err = e.svc.CreateCorrosion(e.ctx, w.ID, 0, "ultrasonic", 10, baseTime, "RPT-2")
	e.must(err)
	return w.ID
}

func TestReplacementRoundReuseStaysWithinPlanWellbore(t *testing.T) {
	e := newTestEnv(t)
	w1, _, ruleID := e.scaffold()
	first := e.submitReadyPlan(w1, ruleID, "ROUND-W1")
	_, err := e.svc.StartPlanTest(e.ctx, first.ID, first.Version, 1, "一井阶段", 15)
	e.must(err)
	w1Info, err := e.svc.GetWellbore(e.ctx, w1)
	e.must(err)
	w2 := annotationSecondReadyWell(t, e, w1Info.GroupID, ruleID)
	second := e.submitReadyPlan(w2, ruleID, "ROUND-W2")
	secondTest, err := e.svc.StartPlanTest(e.ctx, second.ID, second.Version, 1, "二井阶段", 15)
	e.must(err)
	rounds, _, err := e.svc.ListRounds(e.ctx, w2, 0, 20)
	e.must(err)
	for _, round := range rounds {
		if round.ID == secondTest.RoundID {
			return
		}
	}
	t.Fatalf("二井试验复用了其他井筒的轮次: test=%+v rounds=%+v", secondTest, rounds)
}

func TestAnnotationControlReplacementSingleWellRoundReuse(t *testing.T) {
	e := newTestEnv(t)
	w, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(w, ruleID, "ROUND-CONTROL")
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "单井阶段", 15)
	e.must(err)
	rounds, _, err := e.svc.ListRounds(e.ctx, w, 0, 20)
	e.must(err)
	if len(rounds) != 1 || rounds[0].ID != test.RoundID {
		t.Fatalf("单井试验应复用本井筒轮次: test=%+v rounds=%+v", test, rounds)
	}
}
