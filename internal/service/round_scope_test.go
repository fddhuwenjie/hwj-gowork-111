package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// scaffoldSecond 在同一井组内再搭建一口井筒（结构与校准就绪），与 scaffold() 风格一致。
// 复用同一已发布规则版本；返回井筒与传感器 ID。
func (e *testEnv) scaffoldSecond(ruleID int64) (wellboreID, sensorID int64) {
	e.t.Helper()
	// scaffold() 已创建 site=S1、group=G1、井筒 W1、规则 RV1。
	wb, err := e.svc.CreateWellbore(e.ctx, 1, "W2", "二井",
		domain.WellDual, domain.RiskMedium, 2500)
	e.must(err)
	_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8.05, 0, 2400, "N80")
	e.must(err)
	_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
	e.must(err)
	sn, err := e.svc.CreateSensor(e.ctx, wb.ID, "P2", "wellhead", 0, 40, 0.5)
	e.must(err)
	// 校准覆盖计划窗口 [2026-09-01, 2026-09-30] 与压力区间 [5, 30]。
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1,
		baseTime, 365, 0, 40, 5, 30,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	e.must(err)
	return wb.ID, sn.ID
}

// TestPrePermitRoundReuseScopedToOwnWellbore 验证：许可前检测轮次只能复用本井筒的开放轮次。
// 复现场景：一井、二井均完成结构/校准/隔离；先启动一井的许可前试验（轮次未封存），
// 再启动二井的许可前试验。二井的试验必须挂到二井自己的轮次，而不是一井尚未封存的轮次。
func TestPrePermitRoundReuseScopedToOwnWellbore(t *testing.T) {
	e := newTestEnv(t)
	wb1, sn1, ruleID := e.scaffold()
	wb2, sn2 := e.scaffoldSecond(ruleID)
	_ = sn1
	_ = sn2

	// 两口井各自申报→校核→隔离，进入 isolated/testing 就绪。
	plan1 := e.submitReadyPlan(wb1, ruleID, "PL-A")
	plan2 := e.submitReadyPlan(wb2, ruleID, "PL-B")

	// 先启动一井的许可前试验（阶段1），轮次保持 open（未封存）。
	p1, err := e.svc.GetPlan(e.ctx, plan1.ID)
	e.must(err)
	test1, err := e.svc.StartPlanTest(e.ctx, p1.ID, p1.Version, 1, "30%阶梯", 15)
	e.must(err)

	// 一井的轮次应已创建且处于 open。
	rounds1, _, err := e.svc.ListRounds(e.ctx, wb1, 0, 50)
	e.must(err)
	var wb1RoundID int64
	var foundPrePermit1 bool
	for _, r := range rounds1 {
		if r.Reason == domain.RoundPrePermit {
			wb1RoundID = r.ID
			foundPrePermit1 = true
			if r.Status != domain.RoundOpen {
				t.Fatalf("一井许可前轮次应保持 open，实际 %s", r.Status)
			}
		}
	}
	if !foundPrePermit1 {
		t.Fatal("一井应已创建许可前检测轮次")
	}
	if test1.RoundID != wb1RoundID {
		t.Fatalf("一井试验应挂到一井轮次 %d，实际 %d", wb1RoundID, test1.RoundID)
	}

	// 再启动二井的许可前试验：必须复用/新建二井自己的轮次，
	// 而非复用一井尚未封存的开放轮次。
	p2, err := e.svc.GetPlan(e.ctx, plan2.ID)
	e.must(err)
	test2, err := e.svc.StartPlanTest(e.ctx, p2.ID, p2.Version, 1, "30%阶梯", 15)
	e.must(err)
	if test2.RoundID == test1.RoundID {
		t.Fatalf("二井试验不得复用一井轮次 %d，应使用二井自己的开放轮次", test1.RoundID)
	}

	// 二井试验所在轮次必须归属二井。
	round2, err := e.svc.Rounds.GetByID(e.ctx, e.db, test2.RoundID)
	e.must(err)
	if round2.WellboreID != wb2 {
		t.Fatalf("二井试验轮次应归属井筒 %d，实际归属 %d", wb2, round2.WellboreID)
	}
	if round2.Reason != domain.RoundPrePermit {
		t.Fatalf("二井轮次原因应为 pre_permit，实际 %s", round2.Reason)
	}
	if round2.Status != domain.RoundOpen {
		t.Fatalf("二井轮次应处于 open，实际 %s", round2.Status)
	}

	// 一井轮次不应被二井试验污染（无二井试验挂载其下）。
	tests1, err := e.svc.Tests.ListByRound(e.ctx, e.db, wb1RoundID)
	e.must(err)
	for _, tt := range tests1 {
		if tt.ID == test2.ID {
			t.Fatal("二井试验不得挂载到一井的检测轮次下")
		}
	}

	// 二井应有自己的许可前轮次记录。
	rounds2, _, err := e.svc.ListRounds(e.ctx, wb2, 0, 50)
	e.must(err)
	var foundPrePermit2 bool
	for _, r := range rounds2 {
		if r.Reason == domain.RoundPrePermit && r.ID == round2.ID {
			foundPrePermit2 = true
		}
	}
	if !foundPrePermit2 {
		t.Fatal("二井应已创建自己的许可前检测轮次")
	}
}

// TestPrePermitRoundReuseWithinSameWellbore 单井场景：同一井筒多次启动试验复用同一开放轮次，
// 且轮次封存后不再被复用（须新建本井开放轮次）。
// 修复后该行为必须保持正常。注意：计划级试验仅能在计划 testing 期内启动，
// 因此“封存后不复用”通过基线轮次（无计划）路径验证，二者共用同一轮次复用逻辑。
func TestPrePermitRoundReuseWithinSameWellbore(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-S")

	// 阶段1 试验：创建本井开放 pre_permit 轮次。
	p, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test1, err := e.svc.StartPlanTest(e.ctx, p.ID, p.Version, 1, "阶段1", 15)
	e.must(err)

	// 阶段2 试验（轮次尚未封存）：应复用同一开放轮次。
	p, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test2, err := e.svc.StartPlanTest(e.ctx, p.ID, p.Version, 2, "阶段2", 25)
	e.must(err)
	if test1.RoundID != test2.RoundID {
		t.Fatalf("同一井筒未封存轮次应被复用，阶段1轮次=%d 阶段2轮次=%d", test1.RoundID, test2.RoundID)
	}

	// 阶段1 读数采集并封存（但阶段2仍 collecting，轮次整体不封存）。
	_, err = e.svc.AddReadings(e.ctx, test1.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.0, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	seal1, err := e.svc.SealTest(e.ctx, test1.ID, test1.Version)
	e.must(err)
	if seal1.Test.Status != domain.TestPassed {
		t.Fatalf("阶段1封存应通过，实际 %s", seal1.Test.Status)
	}
	// 阶段2未封存 → 轮次保持 open。
	round, err := e.svc.Rounds.GetByID(e.ctx, e.db, test1.RoundID)
	e.must(err)
	if round.Status != domain.RoundOpen {
		t.Fatalf("尚有未封存试验时轮次应保持 open，实际 %s", round.Status)
	}

	// 阶段2采集并封存 → 轮次封存。
	_, err = e.svc.AddReadings(e.ctx, test2.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 2, PressureMPa: 25.0, MeasuredAt: baseTime.Add(2 * time.Hour)},
	})
	e.must(err)
	seal2, err := e.svc.SealTest(e.ctx, test2.ID, test2.Version)
	e.must(err)
	if seal2.Test.Status != domain.TestPassed {
		t.Fatalf("阶段2封存应通过，实际 %s", seal2.Test.Status)
	}
	round, err = e.svc.Rounds.GetByID(e.ctx, e.db, test1.RoundID)
	e.must(err)
	if round.Status != domain.RoundSealed {
		t.Fatalf("全部试验封存后轮次应 sealed，实际 %s", round.Status)
	}

	// 轮次封存后通过基线轮次路径再启动试验：已封存轮次不得被复用，
	// 须新建本井的开放轮次（此处 OpenRound 显式新建 baseline 轮次）。
	sealedRoundID := test1.RoundID
	newRound, err := e.svc.OpenRound(e.ctx, wellboreID, domain.RoundBaseline)
	e.must(err)
	if newRound.ID == sealedRoundID {
		t.Fatal("已封存轮次不得被复用，应新建本井开放轮次")
	}
	if newRound.WellboreID != wellboreID {
		t.Fatalf("新轮次应归属本井筒 %d，实际 %d", wellboreID, newRound.WellboreID)
	}
	if newRound.Status != domain.RoundOpen {
		t.Fatalf("新轮次应处于 open，实际 %s", newRound.Status)
	}
}
