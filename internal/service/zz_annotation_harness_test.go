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

func TestAnnotationBug29(t *testing.T) { e:=newTestEnv(t); wb,_,_:=e.scaffold(); rd,err:=e.svc.OpenRound(e.ctx,wb,domain.RoundBaseline); e.must(err); pt,err:=e.svc.StartRoundTest(e.ctx,rd.ID,1,"边界",15); e.must(err); from:=baseTime.Add(time.Hour); to:=baseTime.Add(2*time.Hour); _,err=e.svc.AddReadings(e.ctx,pt.ID,[]domain.ReadingInput{{SensorCode:"P1",StageNo:1,PressureMPa:14,MeasuredAt:from},{SensorCode:"P1",StageNo:1,PressureMPa:16,MeasuredAt:to}}); e.must(err); w,err:=e.svc.GetWellbore(e.ctx,wb); e.must(err); trend,err:=e.svc.GroupPressureTrend(e.ctx,w.GroupID,from,to); e.must(err); if len(trend)!=1||len(trend[0].Sensors)!=1||len(trend[0].Sensors[0].Points)!=2 { t.Fatalf("闭区间边界读数缺失: %+v",trend) } }
func TestAnnotationControlBug29(t *testing.T) { e:=newTestEnv(t); wb,_,_:=e.scaffold(); w,err:=e.svc.GetWellbore(e.ctx,wb); e.must(err); trend,err:=e.svc.GroupPressureTrend(e.ctx,w.GroupID,baseTime.Add(-time.Hour),baseTime); e.must(err); if len(trend)!=1||len(trend[0].Sensors)!=0 { t.Fatalf("无读数窗口应为空: %+v",trend) } }
