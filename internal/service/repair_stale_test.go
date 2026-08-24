package service

import (
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestCloseRepairVersionConflictLeavesNoOrphanRound 复现：
// 维修完工后用过期版本号提交关闭请求，关闭因乐观锁冲突而失败。
// 关闭失败必须整体回滚，不得残留任何没有完整关联的复测轮次。
func TestCloseRepairVersionConflictLeavesNoOrphanRound(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-CR")

	// 阶段1 越限读数触发异常。
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 35.0, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	seal, err := e.svc.SealTest(e.ctx, test.ID, test.Version)
	e.must(err)
	if len(seal.AnomalyIDs) == 0 {
		t.Fatal("越限读数必须生成异常")
	}
	anomalyID := seal.AnomalyIDs[0]

	// 定位 → 维修 → 完工。
	anomaly, err := e.svc.LocateAnomaly(e.ctx, anomalyID, 1, "井口阀门泄漏")
	e.must(err)
	repair, err := e.svc.CreateRepair(e.ctx, anomalyID, anomaly.Version, "更换阀门", "检修一班",
		baseTime.Add(72*time.Hour))
	e.must(err)
	repair, err = e.svc.FinishRepair(e.ctx, repair.ID, repair.Version)
	e.must(err)

	// 关闭前的轮次基线数。
	roundsBefore, _, err := e.svc.Rounds.ListByWellbore(e.ctx, e.db, wellboreID, domain.PageParams{Cursor: 0, Limit: 200})
	e.must(err)
	before := len(roundsBefore)

	// 用过期版本号提交关闭 → 乐观锁冲突，必须整体回滚。
	stale := repair.Version - 1
	_, err = e.svc.CloseRepair(e.ctx, repair.ID, stale, "复测阶梯", 15)
	if err == nil {
		t.Fatal("过期版本号关闭必须失败")
	}
	if domain.CodeOf(err) != domain.CodeVersionConflict {
		t.Fatalf("关闭失败应返回 version_conflict，实际 %v", err)
	}

	// 不变量：关闭失败不得残留任何复测轮次。
	roundsAfter, _, err := e.svc.Rounds.ListByWellbore(e.ctx, e.db, wellboreID, domain.PageParams{Cursor: 0, Limit: 200})
	e.must(err)
	if len(roundsAfter) != before {
		t.Fatalf("关闭失败后轮次数应保持 %d，实际 %d（残留复测轮次）", before, len(roundsAfter))
	}
	// 不得残留未关联复测试验的 post_repair 孤立轮次。
	for _, rd := range roundsAfter {
		if rd.Reason == domain.RoundPostRepair {
			tests, err := e.svc.Tests.ListByRound(e.ctx, e.db, rd.ID)
			e.must(err)
			if len(tests) == 0 {
				t.Fatalf("残留无复测试验关联的 post_repair 轮次 %d", rd.ID)
			}
		}
	}
	// 维修仍为 done（未关闭），异常仍为 repairing（未迁移到 retesting）。
	repairAfter, err := e.svc.GetRepair(e.ctx, repair.ID)
	e.must(err)
	if repairAfter.Status != domain.RepairDone {
		t.Fatalf("回滚后维修应保持 done，实际 %s", repairAfter.Status)
	}
	if repairAfter.RetestRoundID != 0 || repairAfter.RetestTestID != 0 {
		t.Fatalf("回滚后维修不得记录复测关联，实际 round=%d test=%d",
			repairAfter.RetestRoundID, repairAfter.RetestTestID)
	}
	anomalyAfter, err := e.svc.GetAnomaly(e.ctx, anomalyID)
	e.must(err)
	if anomalyAfter.Status != domain.AnomalyRepairing {
		t.Fatalf("回滚后异常应保持 repairing，实际 %s", anomalyAfter.Status)
	}
}
