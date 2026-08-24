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

func TestAnnotationBug27(t *testing.T) { e:=newTestEnv(t); wb,_,rule:=e.scaffold(); p:=e.submitReadyPlan(wb,rule,"P27"); strict,err:=e.svc.CreateRule(e.ctx,"R27N","新规则",15,5,20,40,1,60); e.must(err); _,err=e.svc.PublishRule(e.ctx,strict.ID,strict.Version); e.must(err); p,err=e.svc.GetPlan(e.ctx,p.ID); e.must(err); pt,err:=e.svc.StartPlanTest(e.ctx,p.ID,p.Version,1,"冻结版本",15); e.must(err); _,err=e.svc.AddReadings(e.ctx,pt.ID,[]domain.ReadingInput{{SensorCode:"P1",StageNo:1,PressureMPa:16,MeasuredAt:baseTime.Add(time.Hour)}}); e.must(err); sealed,err:=e.svc.SealTest(e.ctx,pt.ID,pt.Version); e.must(err); if sealed.Test.Status!=domain.TestPassed { t.Fatalf("存量计划应按冻结上限 30 通过，实际 %s",sealed.Test.Status) } }
func TestAnnotationControlBug27(t *testing.T) { e:=newTestEnv(t); wb,_,rule:=e.scaffold(); p:=e.submitReadyPlan(wb,rule,"P27C"); p,err:=e.svc.GetPlan(e.ctx,p.ID); e.must(err); pt,err:=e.svc.StartPlanTest(e.ctx,p.ID,p.Version,1,"控制",15); e.must(err); _,err=e.svc.AddReadings(e.ctx,pt.ID,[]domain.ReadingInput{{SensorCode:"P1",StageNo:1,PressureMPa:15,MeasuredAt:baseTime.Add(time.Hour)}}); e.must(err); sealed,err:=e.svc.SealTest(e.ctx,pt.ID,pt.Version); e.must(err); if sealed.Test.Status!=domain.TestPassed { t.Fatalf("未换规则应通过: %s",sealed.Test.Status) } }
