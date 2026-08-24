package service

import (
	"testing"

	"gasstorage/internal/domain"
)

// TestIsolationStaleVersionRollback 过期计划版本申请井口隔离必须返回
// version_conflict 并整笔回滚：无在役隔离记录、计划状态不推进。
// 覆盖全部隔离措施类型——此前 downhole_plug 分支绕过乐观锁，
// 过期版本被静默接受并残留 active 隔离。
func TestIsolationStaleVersionRollback(t *testing.T) {
	for _, mt := range []string{"wellhead_valve", "surface_choke", "downhole_plug"} {
		t.Run(mt, func(t *testing.T) {
			e := newTestEnv(t)
			wellboreID, _, ruleID := e.scaffold()
			start, end := planWindow()
			plan, err := e.svc.SubmitPlan(e.ctx, wellboreID, "PL-"+mt, domain.PlanInjection, 25, start, end, ruleID)
			e.must(err)
			_, err = e.svc.NeighborCheck(e.ctx, plan.ID, plan.Version)
			e.must(err)
			plan, err = e.svc.GetPlan(e.ctx, plan.ID)
			e.must(err)
			current := plan.Version

			// 用过期版本申请隔离，必须冲突。
			iso, err := e.svc.ApplyIsolation(e.ctx, plan.ID, current-1, mt, "张三")
			if err == nil {
				t.Fatalf("%s：过期版本应返回 version_conflict，却成功: %+v", mt, iso)
			}
			if domain.CodeOf(err) != domain.CodeVersionConflict {
				t.Fatalf("%s：过期版本应返回 version_conflict，实际 %v", mt, err)
			}

			// 回滚验证：无在役隔离记录。
			if active, err := e.svc.Isolations.ActiveByPlan(e.ctx, e.db, plan.ID); err != nil || active != nil {
				t.Fatalf("%s：回滚后不得存在在役隔离，active=%v err=%v", mt, active, err)
			}
			// isolation 表不得残留任何记录。
			var n int
			e.must(e.db.QueryRowContext(e.ctx, `SELECT COUNT(1) FROM isolation WHERE plan_id = ?`, plan.ID).Scan(&n))
			if n != 0 {
				t.Fatalf("%s：回滚后 isolation 表不应残留记录，实际 %d 条", mt, n)
			}
			// 计划状态与版本保持不变。
			after, err := e.svc.GetPlan(e.ctx, plan.ID)
			e.must(err)
			if after.Status != domain.PlanNeighborChecked || after.Version != current {
				t.Fatalf("%s：回滚后计划应保持 neighbor_checked/v%d，实际 %s/v%d",
					mt, current, after.Status, after.Version)
			}
		})
	}
}

// TestIsolationDownholePlugValidVersion downhole_plug 在正确版本下仍应正常生效。
// 防止修复后误伤 downhole_plug 的合法路径。
func TestIsolationDownholePlugValidVersion(t *testing.T) {
	e := newTestEnv(t)
	wellboreID, _, ruleID := e.scaffold()
	start, end := planWindow()
	plan, err := e.svc.SubmitPlan(e.ctx, wellboreID, "PL-DH-OK", domain.PlanInjection, 25, start, end, ruleID)
	e.must(err)
	_, err = e.svc.NeighborCheck(e.ctx, plan.ID, plan.Version)
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)

	iso, err := e.svc.ApplyIsolation(e.ctx, plan.ID, plan.Version, "downhole_plug", "张三")
	e.must(err)
	if iso.Status != domain.IsolationActive {
		t.Fatalf("隔离应为 active，实际 %s", iso.Status)
	}
	after, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	if after.Status != domain.PlanIsolated {
		t.Fatalf("计划应为 isolated，实际 %s", after.Status)
	}
	if after.Version != plan.Version+1 {
		t.Fatalf("计划版本应自增，实际 %d", after.Version)
	}
}
