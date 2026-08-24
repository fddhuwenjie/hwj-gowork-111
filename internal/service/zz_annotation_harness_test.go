package service

import (
	"testing"

	"gasstorage/internal/domain"
)

func neighborCheckStatus(t *testing.T, firstKind, secondKind domain.PlanKind) domain.PlanStatus {
	t.Helper()
	e := newTestEnv(t)
	site, err := e.svc.CreateSite(e.ctx, "SITE-WARN", "提示校核库", "")
	e.must(err)
	group, err := e.svc.CreateGroup(e.ctx, site.ID, "GROUP-WARN", "提示校核组")
	e.must(err)
	createWell := func(code string) int64 {
		w, createErr := e.svc.CreateWellbore(e.ctx, group.ID, code, code, domain.WellDual, domain.RiskLow, 1000)
		e.must(createErr)
		_, createErr = e.svc.AddCasing(e.ctx, w.ID, 1, "套管", 177, 8, 0, 900, "N80")
		e.must(createErr)
		_, createErr = e.svc.CompleteStructure(e.ctx, w.ID, 1)
		e.must(createErr)
		return w.ID
	}
	w1, w2 := createWell("WARN-W1"), createWell("WARN-W2")
	rule, err := e.svc.CreateRule(e.ctx, "WARN-RULE", "提示规则", 30, 5, 2, 40, 1, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rule.ID, 1)
	e.must(err)
	start, end := planWindow()
	_, err = e.svc.SubmitPlan(e.ctx, w1, "WARN-P1", firstKind, 20, start, end, rule.ID)
	e.must(err)
	p2, err := e.svc.SubmitPlan(e.ctx, w2, "WARN-P2", secondKind, 20, start, end, rule.ID)
	e.must(err)
	conflicts, err := e.svc.NeighborCheck(e.ctx, p2.ID, p2.Version)
	e.must(err)
	if len(conflicts) != 1 {
		t.Fatalf("应得到一个相邻计划冲突: %+v", conflicts)
	}
	after, err := e.svc.GetPlan(e.ctx, p2.ID)
	e.must(err)
	return after.Status
}

func TestWarningConflictDoesNotReject(t *testing.T) {
	if status := neighborCheckStatus(t, domain.PlanInjection, domain.PlanInjection); status != domain.PlanNeighborChecked {
		t.Fatalf("提示冲突不应驳回计划，实际状态 %s", status)
	}
}

func TestAnnotationControlBlockingConflictRejects(t *testing.T) {
	if status := neighborCheckStatus(t, domain.PlanInjection, domain.PlanWithdrawal); status != domain.PlanRejected {
		t.Fatalf("反向计划冲突应驳回，实际状态 %s", status)
	}
}
