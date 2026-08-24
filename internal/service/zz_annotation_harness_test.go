package service

import "testing"

func permitReadyPlan(t *testing.T) (*testEnv, int64, int64) {
	t.Helper()
	e := newTestEnv(t)
	wb, _, ruleID := e.scaffold()
	plan := e.submitReadyPlan(wb, ruleID, "PERMIT-ATOMIC")
	e.runStage(plan, 1, 15, 15, baseTime)
	e.runStage(plan, 2, 25, 25, baseTime)
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	_, err = e.svc.ReviewPlan(e.ctx, plan.ID, plan.Version, "审核员")
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	return e, plan.ID, plan.Version
}

func TestPermitVersionConflictLeavesNoRecord(t *testing.T) {
	e, planID, version := permitReadyPlan(t)
	start, end := planWindow()
	_, err := e.svc.IssuePermit(e.ctx, planID, version+9, "PM-STALE", "审核员", start, end)
	if err == nil {
		t.Fatal("过期版本未被拒绝")
	}
	permit, queryErr := e.svc.Permits.GetByPlan(e.ctx, e.db, planID)
	e.must(queryErr)
	if permit != nil {
		t.Fatalf("版本冲突后留下许可: %+v", permit)
	}
}

func TestAnnotationControlPermitCurrentVersionCommits(t *testing.T) {
	e, planID, version := permitReadyPlan(t)
	start, end := planWindow()
	permit, err := e.svc.IssuePermit(e.ctx, planID, version, "PM-CURRENT", "审核员", start, end)
	e.must(err)
	if permit == nil {
		t.Fatal("当前版本应成功签发许可")
	}
}
