package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestGroupPressureTrendStableAscendingOrder 验证井组压力趋势：
//   - 井筒结果按 id 稳定升序（与列表接口一致，不应被旋转）；
//   - 每个传感器的点按采集时间稳定升序（折线不向后跳）。
func TestGroupPressureTrendStableAscendingOrder(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "华储一库", "华北")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "一组")
	e.must(err)

	// setupWellbore 登记一口井筒并校准一个在役传感器。
	setupWellbore := func(code string) (wbID int64, sensorCode string) {
		wb, err := e.svc.CreateWellbore(e.ctx, grp.ID, code, code,
			domain.WellDual, domain.RiskMedium, 2500)
		e.must(err)
		_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8.05, 0, 2400, "N80")
		e.must(err)
		_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
		e.must(err)
		sensorCode = code + "P"
		sn, err := e.svc.CreateSensor(e.ctx, wb.ID, sensorCode, "wellhead", 0, 40, 0.5)
		e.must(err)
		start, end := planWindow()
		_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1, baseTime, 365, 0, 40, 5, 30, start, end)
		e.must(err)
		return wb.ID, sensorCode
	}

	w1, p1 := setupWellbore("W1")
	w2, p2 := setupWellbore("W2")

	// addAscendingReadings 在基线试验中按时间升序上报若干读数。
	addAscendingReadings := func(wbID int64, sensorCode string, base time.Time) {
		round, err := e.svc.OpenRound(e.ctx, wbID, domain.RoundBaseline)
		e.must(err)
		test, err := e.svc.StartRoundTest(e.ctx, round.ID, 1, "基线", 15)
		e.must(err)
		times := []time.Time{
			base.Add(time.Hour),
			base.Add(2 * time.Hour),
			base.Add(3 * time.Hour),
		}
		inputs := make([]domain.ReadingInput, 0, len(times))
		for _, tm := range times {
			inputs = append(inputs, domain.ReadingInput{
				SensorCode: sensorCode, StageNo: 1, PressureMPa: 15.0, MeasuredAt: tm,
			})
		}
		_, err = e.svc.AddReadings(e.ctx, test.ID, inputs)
		e.must(err)
	}

	day := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	addAscendingReadings(w1, p1, day)
	addAscendingReadings(w2, p2, day)

	from, to := day, day.AddDate(0, 0, 2)
	trend, err := e.svc.GroupPressureTrend(e.ctx, grp.ID, from, to)
	e.must(err)

	// 校验时先收集各井各传感器的点序列，再逐项断言，避免一处失败掩盖另一处。
	if len(trend) != 2 {
		t.Fatalf("应有 2 口井的趋势，实际 %d", len(trend))
	}
	t.Run("井筒顺序按id升序稳定", func(t *testing.T) {
		if trend[0].WellboreID != w1 || trend[1].WellboreID != w2 {
			t.Fatalf("井筒顺序应按 id 升序稳定，实际 %d -> %d（期望 %d -> %d）",
				trend[0].WellboreID, trend[1].WellboreID, w1, w2)
		}
	})
	t.Run("传感器点按采集时间升序", func(t *testing.T) {
		// 每个传感器的点必须按采集时间稳定升序。
		assertAscending := func(wbID, sensorID int64, pts []TrendPoint) {
			t.Helper()
			if len(pts) != 3 {
				t.Fatalf("井筒 %d 传感器 %d 应有 3 个点，实际 %d", wbID, sensorID, len(pts))
			}
			for i := 1; i < len(pts); i++ {
				if !pts[i].MeasuredAt.After(pts[i-1].MeasuredAt) {
					t.Errorf("井筒 %d 传感器 %d 的点未按采集时间升序：idx %d (%s) 早于 idx %d (%s)",
						wbID, sensorID, i, pts[i].MeasuredAt.Format(time.RFC3339),
						i-1, pts[i-1].MeasuredAt.Format(time.RFC3339))
				}
			}
		}
		for _, wt := range trend {
			if len(wt.Sensors) != 1 {
				t.Fatalf("井筒 %d 应有 1 个传感器，实际 %d", wt.WellboreID, len(wt.Sensors))
			}
			assertAscending(wt.WellboreID, wt.Sensors[0].SensorID, wt.Sensors[0].Points)
		}
	})
}
