package service

import (
 "fmt"
 "strings"
 "testing"
 "time"
 "gasstorage/internal/domain"
)

func annotationReadyPlan(t *testing.T, e *testEnv, no string) (*domain.Plan, int64, int64) {
    t.Helper()
    wb, _, rule := e.scaffold()
    p := e.submitReadyPlan(wb, rule, no)
    e.runStage(p, 1, 15, 15, baseTime.Add(time.Hour))
    e.runStage(p, 2, 15, 15, baseTime.Add(2*time.Hour))
    p, err := e.svc.GetPlan(e.ctx, p.ID); e.must(err)
    _, err = e.svc.ReviewPlan(e.ctx, p.ID, p.Version, "复核员"); e.must(err)
    p, err = e.svc.GetPlan(e.ctx, p.ID); e.must(err)
    return p, wb, rule
}

var _ = fmt.Sprintf
var _ = strings.Contains
var _ = time.Time{}

func annotationRepair(t *testing.T, e *testEnv, no string) (*domain.Repair, int64) {
    t.Helper()
    wb, _, rule := e.scaffold()
    p := e.submitReadyPlan(wb, rule, no)
    p, err := e.svc.GetPlan(e.ctx, p.ID); e.must(err)
    test, err := e.svc.StartPlanTest(e.ctx, p.ID, p.Version, 1, "异常阶段", 15); e.must(err)
    _, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{{SensorCode:"P1", StageNo:1, PressureMPa:35, MeasuredAt:baseTime.Add(time.Hour)}}); e.must(err)
    sealed, err := e.svc.SealTest(e.ctx, test.ID, test.Version); e.must(err)
    a, err := e.svc.LocateAnomaly(e.ctx, sealed.AnomalyIDs[0], 1, "井口泄漏"); e.must(err)
    rp, err := e.svc.CreateRepair(e.ctx, a.ID, a.Version, "更换阀门", "检修班", baseTime.Add(72*time.Hour)); e.must(err)
    rp, err = e.svc.FinishRepair(e.ctx, rp.ID, rp.Version); e.must(err)
    return rp, wb
}

func TestAnnotationBug25(t *testing.T) { e:=newTestEnv(t); site,err:=e.svc.CreateSite(e.ctx,"S25","库",""); e.must(err); grp,err:=e.svc.CreateGroup(e.ctx,site.ID,"G25","组"); e.must(err); w1,err:=e.svc.CreateWellbore(e.ctx,grp.ID,"I25","注井",domain.WellInjection,domain.RiskLow,1000); e.must(err); w2,err:=e.svc.CreateWellbore(e.ctx,grp.ID,"W25","采井",domain.WellWithdrawal,domain.RiskLow,1000); e.must(err); for _,w:=range []*domain.Wellbore{w1,w2} { _,err=e.svc.AddCasing(e.ctx,w.ID,1,"套管",177,8,0,900,"N80"); e.must(err); _,err=e.svc.CompleteStructure(e.ctx,w.ID,w.Version); e.must(err) }; rv,err:=e.svc.CreateRule(e.ctx,"R25","规则",30,5,2,40,1,60); e.must(err); _,err=e.svc.PublishRule(e.ctx,rv.ID,rv.Version); e.must(err); st,en:=planWindow(); p1,err:=e.svc.SubmitPlan(e.ctx,w1.ID,"P25A",domain.PlanInjection,20,st,en,rv.ID); e.must(err); _,err=e.svc.NeighborCheck(e.ctx,p1.ID,p1.Version); e.must(err); p2,err:=e.svc.SubmitPlan(e.ctx,w2.ID,"P25B",domain.PlanWithdrawal,20,st,en,rv.ID); e.must(err); _,err=e.svc.NeighborCheck(e.ctx,p2.ID,p2.Version); e.must(err); p2,err=e.svc.GetPlan(e.ctx,p2.ID); e.must(err); if p2.Status!=domain.PlanRejected { t.Fatalf("应先被拒绝: %s",p2.Status) }; _,err=e.svc.ApplyIsolation(e.ctx,p2.ID,p2.Version,"wellhead_valve","操作员"); if err==nil { t.Fatal("被拒绝计划不能隔离") } }
func TestAnnotationControlBug25(t *testing.T) { e:=newTestEnv(t); wb,_,rule:=e.scaffold(); p:=e.submitReadyPlan(wb,rule,"P25C"); if p.Status!=domain.PlanIsolated { t.Fatalf("正常计划应可隔离: %s",p.Status) } }
