package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

func trendPointCount(t *testing.T, measuredAt, from time.Time) int {
	t.Helper()
	e := newTestEnv(t)
	wb, _, _ := e.scaffold()
	round, err := e.svc.OpenRound(e.ctx, wb, domain.RoundBaseline)
	e.must(err)
	test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{{SensorCode: "P1", StageNo: 1, PressureMPa: 10, MeasuredAt: measuredAt}})
	e.must(err)
	got, err := e.svc.GroupPressureTrend(e.ctx, 1, from, from.Add(time.Hour))
	e.must(err)
	if len(got) == 0 || len(got[0].Sensors) == 0 {
		return 0
	}
	return len(got[0].Sensors[0].Points)
}

func TestTrendWindowIncludesStart(t *testing.T) {
	if count := trendPointCount(t, baseTime, baseTime); count != 1 {
		t.Fatalf("起点读数缺失: %d", count)
	}
}

func TestAnnotationControlTrendWindowInterior(t *testing.T) {
	if count := trendPointCount(t, baseTime.Add(time.Minute), baseTime); count != 1 {
		t.Fatalf("窗口内部读数缺失: %d", count)
	}
}
