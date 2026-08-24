package service

import (
	"context"
	"testing"
	"time"

	"gasstorage/internal/domain"
)

// TestOptimisticLockConflict 乐观锁：旧版本更新必须冲突。
func TestOptimisticLockConflict(t *testing.T) {
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "S1", "库", "")
	e.must(err)
	// 第一次更新成功。
	if _, err := e.svc.UpdateSite(e.ctx, site.ID, "库-新", "", site.Version); err != nil {
		e.must(err)
	}
	// 用旧版本再次更新 → version_conflict。
	_, err = e.svc.UpdateSite(e.ctx, site.ID, "库-再改", "", site.Version)
	if err == nil || domain.CodeOf(err) != domain.CodeVersionConflict {
		t.Fatalf("旧版本更新应返回 version_conflict，实际 %v", err)
	}
}

// TestDuplicateReadingIdempotent 重复上报读数按唯一键幂等去重。
func TestDuplicateReadingIdempotent(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-DUP")
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	batch := []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 15.0, MeasuredAt: baseTime.Add(time.Hour)},
	}
	res1, err := e.svc.AddReadings(e.ctx, test.ID, batch)
	e.must(err)
	if res1.Accepted != 1 {
		t.Fatalf("首次应接受 1 条，实际 %+v", res1)
	}
	res2, err := e.svc.AddReadings(e.ctx, test.ID, batch)
	e.must(err)
	if res2.Duplicate != 1 || res2.Accepted != 0 {
		t.Fatalf("重复上报应去重，实际 %+v", res2)
	}
	// 封存仍应通过（读数完整）。
	seal, err := e.svc.SealTest(e.ctx, test.ID, test.Version)
	e.must(err)
	if seal.Test.Status != domain.TestPassed {
		t.Fatalf("去重后封存应通过，实际 %s", seal.Test.Status)
	}
}

// TestStablePagination 稳定分页：游标翻页不重不漏。
func TestStablePagination(t *testing.T) {
	e := newTestEnv(t)
	var ids []int64
	for i := 0; i < 7; i++ {
		site, err := e.svc.CreateSite(e.ctx, "S-"+string(rune('A'+i)), "库", "")
		e.must(err)
		ids = append(ids, site.ID)
	}
	seen := map[int64]bool{}
	var cursor int64
	pages := 0
	for {
		items, next, err := e.svc.ListSites(e.ctx, cursor, 3)
		e.must(err)
		pages++
		for _, it := range items {
			if seen[it.ID] {
				t.Fatalf("分页出现重复记录 %d", it.ID)
			}
			seen[it.ID] = true
		}
		if next == 0 {
			break
		}
		cursor = next
		if pages > 10 {
			t.Fatal("分页未收敛")
		}
	}
	if len(seen) != 7 {
		t.Fatalf("分页应覆盖 7 条记录，实际 %d", len(seen))
	}
	// 中途新增数据不影响已翻页结果稳定性：新增一条再从头翻，仍按主键升序。
	if _, err := e.svc.CreateSite(e.ctx, "S-Z", "库", ""); err != nil {
		e.must(err)
	}
	items, next, err := e.svc.ListSites(e.ctx, 0, 3)
	e.must(err)
	if len(items) != 3 || next == 0 {
		t.Fatalf("第一页应为 3 条且有下一页游标: %d/%d", len(items), next)
	}
	for i := 1; i < len(items); i++ {
		if items[i].ID <= items[i-1].ID {
			t.Fatal("分页必须按主键升序")
		}
	}
}

// TestTransactionRollback 事务回滚：隔离步骤失败时计划状态不被改变。
func TestTransactionRollback(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	start, end := planWindow()
	plan, err := e.svc.SubmitPlan(e.ctx, wellboreID, "PL-RB", domain.PlanInjection, 25, start, end, ruleID)
	e.must(err)
	// 计划仍是 submitted（未做相邻校核），隔离触发状态机错误 → 整体回滚。
	_, err = e.svc.ApplyIsolation(e.ctx, plan.ID, plan.Version, "wellhead_valve", "张三")
	if err == nil {
		t.Fatal("未完成校核的计划禁止隔离")
	}
	// 回滚验证：无隔离记录、计划状态保持 submitted。
	iso, err := e.svc.Isolations.ActiveByPlan(e.ctx, e.db, plan.ID)
	e.must(err)
	if iso != nil {
		t.Fatal("回滚后不得存在在役隔离")
	}
	after, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if after.Status != domain.PlanSubmitted {
		t.Fatalf("回滚后计划状态应保持 submitted，实际 %s", after.Status)
	}
}

// TestSealRollback 封存事务回滚：版本错误时试验状态不变、不产生异常。
func TestSealRollback(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-SRB")
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, 1, "阶段1", 15)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: 1, PressureMPa: 35, MeasuredAt: baseTime.Add(time.Hour)},
	})
	e.must(err)
	// 错误版本 → 回滚，试验仍为 collecting，且无异常生成。
	_, err = e.svc.SealTest(e.ctx, test.ID, test.Version+99)
	if err == nil {
		t.Fatal("错误版本封存必须失败")
	}
	after, err := e.svc.GetTest(e.ctx, test.ID)
	e.must(err)
	if after.Status != domain.TestCollecting {
		t.Fatalf("回滚后试验应保持 collecting，实际 %s", after.Status)
	}
	open, err := e.svc.Anomalies.ListOpenByWellbore(e.ctx, e.db, wellboreID)
	e.must(err)
	if len(open) != 0 {
		t.Fatalf("回滚后不得残留异常，实际 %d 个", len(open))
	}
}

// TestIssuePermitStaleVersionConflict 过期版本签发许可：必须返回 version_conflict，
// 且事务整体回滚——不得残留许可记录、审计记录，计划不得迁移到 permitted。
// 许可创建与计划迁移必须原子完成。
func TestIssuePermitStaleVersionConflict(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-SVC")
	e.runStage(plan, 1, 15, 15.0, baseTime.Add(time.Hour))
	e.runStage(plan, 2, 25, 25.0, baseTime.Add(2*time.Hour))
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if _, err := e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "李四"); err != nil {
		e.must(err)
	}
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	current := plan.Version
	// 模拟并发：计划在审核人持有的快照之后被改动（version 自增，状态不变）。
	_, err = e.db.ExecContext(context.Background(),
		`UPDATE plan SET version=version+1, updated_at=? WHERE id=?`,
		domain.FormatTime(baseTime), plan.ID)
	e.must(err)
	// 审核人仍持有过期 version → 必须返回 version_conflict。
	_, err = e.svc.IssuePermit(e.ctx, plan.ID, current, "PM-SVC", "李四",
		baseTime.Add(3*time.Hour), baseTime.AddDate(0, 3, 0))
	if err == nil || domain.CodeOf(err) != domain.CodeVersionConflict {
		t.Fatalf("过期版本签发许可应返回 version_conflict，实际 %v", err)
	}
	// 不得残留无法追溯的许可记录。
	perm, err := e.svc.Permits.GetByPlan(e.ctx, e.db, plan.ID)
	e.must(err)
	if perm != nil {
		t.Fatalf("版本冲突后不得残留许可记录，实际 %+v", perm)
	}
	// 审计不得残留签发记录。
	var n int
	e.must(e.db.QueryRowContext(context.Background(),
		`SELECT COUNT(1) FROM audit_log WHERE action = 'permit.issue'`).Scan(&n))
	if n != 0 {
		t.Fatal("版本冲突后不得残留签发审计")
	}
	// 计划不得迁移到 permitted。
	after, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if after.Status == domain.PlanPermitted {
		t.Fatalf("版本冲突后计划不得迁移到 permitted，实际 %s", after.Status)
	}
}

// TestIssuePermitRollback 许可签发回滚：前置缺口导致失败时许可不落库。
func TestIssuePermitRollback(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wellboreID, ruleID, "PL-PRB")
	// 只完成阶段 1（规则要求 2 阶段）→ 试验缺口。
	e.runStage(plan, 1, 15, 15.0, baseTime.Add(time.Hour))
	// 手动把计划推进到 reviewing 不合法，直接尝试从 testing 签发也应失败。
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	_, err = e.svc.IssuePermit(e.ctx, plan.ID, plan.Version, "PM-X", "李四",
		baseTime.Add(2*time.Hour), baseTime.AddDate(0, 2, 0))
	if err == nil {
		t.Fatal("存在试验缺口时禁止签发许可")
	}
	perm, err := e.svc.Permits.GetByPlan(e.ctx, e.db, plan.ID)
	e.must(err)
	if perm != nil {
		t.Fatal("回滚后不得存在许可记录")
	}
	// 审计不得残留签发记录。
	var n int
	e.must(e.db.QueryRowContext(context.Background(),
		`SELECT COUNT(1) FROM audit_log WHERE action = 'permit.issue'`).Scan(&n))
	if n != 0 {
		t.Fatal("回滚后不得残留签发审计")
	}
}
