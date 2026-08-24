package service

import (
	"testing"
	"time"
	"gasstorage/internal/domain"
)

func TestAnnotationBug34(t *testing.T) {
	e := newTestEnv(t)
	wb, _, rule := e.scaffold()
	start, end := planWindow()
	p, err := e.svc.SubmitPlan(e.ctx, wb, "P34", domain.PlanWithdrawal, 25, start, end, rule); e.must(err)
	_, err = e.svc.NeighborCheck(e.ctx, p.ID, p.Version); e.must(err)
	p, err = e.svc.GetPlan(e.ctx, p.ID); e.must(err)
	_, err = e.svc.ApplyIsolation(e.ctx, p.ID, p.Version, "wellhead_valve", "隔离员"); e.must(err)
	p, err = e.svc.GetPlan(e.ctx, p.ID); e.must(err)
	e.runStage(p, 1, 15, 15, baseTime.Add(time.Hour)); e.runStage(p, 2, 15, 15, baseTime.Add(2*time.Hour))
	p, err = e.svc.GetPlan(e.ctx, p.ID); e.must(err)
	_, err = e.svc.ReviewPlan(e.ctx, p.ID, p.Version, "复核员"); e.must(err)
	p, err = e.svc.GetPlan(e.ctx, p.ID); e.must(err)
	_, err = e.svc.SubmitPlan(e.ctx, wb, "P34-NEIGHBOR", domain.PlanInjection, 20, start, end, rule); e.must(err)
	pm, err := e.svc.IssuePermit(e.ctx, p.ID, p.Version, "PM-34", "签发员", baseTime, baseTime.AddDate(0, 1, 0)); e.must(err)
	saved, err := e.svc.GetPermit(e.ctx, pm.ID); e.must(err)
	byPlan, err := e.svc.Permits.GetByPlan(e.ctx, e.db, p.ID); e.must(err)
	if pm.PlanID != p.ID || saved.PlanID != p.ID || byPlan == nil || byPlan.ID != pm.ID { t.Fatalf("许可计划关联错误: returned=%+v saved=%+v byPlan=%+v wantPlan=%d", pm, saved, byPlan, p.ID) }
}

func TestAnnotationControlBug34(t *testing.T) {
	e := newTestEnv(t)
	wb, _, rule := e.scaffold()
	p := e.submitReadyPlan(wb, rule, "P34C")
	e.runStage(p, 1, 15, 15, baseTime.Add(time.Hour)); e.runStage(p, 2, 15, 15, baseTime.Add(2*time.Hour))
	p, err := e.svc.GetPlan(e.ctx, p.ID); e.must(err)
	_, err = e.svc.ReviewPlan(e.ctx, p.ID, p.Version, "复核员"); e.must(err)
	p, err = e.svc.GetPlan(e.ctx, p.ID); e.must(err)
	pm, err := e.svc.IssuePermit(e.ctx, p.ID, p.Version, "PM-34C", "签发员", baseTime, baseTime.AddDate(0, 1, 0)); e.must(err)
	saved, err := e.svc.GetPermit(e.ctx, pm.ID); e.must(err)
	if pm.PlanID != p.ID || saved.PlanID != p.ID { t.Fatalf("注气控制计划关联错误: returned=%+v saved=%+v wantPlan=%d", pm, saved, p.ID) }
}
