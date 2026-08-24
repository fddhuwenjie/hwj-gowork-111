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

func TestAnnotationBug30(t *testing.T) { e:=newTestEnv(t); wb,_,_:=e.scaffold(); sn,err:=e.svc.CreateSensor(e.ctx,wb,"P2","annulus",0,40,0.5); e.must(err); _,err=e.svc.CalibrateSensor(e.ctx,sn.ID,sn.Version,baseTime,365,0,40,5,30,time.Date(2026,9,1,0,0,0,0,time.UTC),time.Date(2026,9,30,0,0,0,0,time.UTC)); e.must(err); rd,err:=e.svc.OpenRound(e.ctx,wb,domain.RoundBaseline); e.must(err); pt,err:=e.svc.StartRoundTest(e.ctx,rd.ID,1,"双传感器",15); e.must(err); _,err=e.svc.AddReadings(e.ctx,pt.ID,[]domain.ReadingInput{{SensorCode:"P1",StageNo:1,PressureMPa:14,MeasuredAt:baseTime.Add(time.Hour)},{SensorCode:"P2",StageNo:1,PressureMPa:16,MeasuredAt:baseTime.Add(time.Hour)}}); e.must(err); w,err:=e.svc.GetWellbore(e.ctx,wb); e.must(err); trend,err:=e.svc.GroupPressureTrend(e.ctx,w.GroupID,baseTime,baseTime.Add(2*time.Hour)); e.must(err); if len(trend)!=1||len(trend[0].Sensors)!=2 { t.Fatalf("传感器序列被合并: %+v",trend) }; for _,s:=range trend[0].Sensors { if len(s.Points)!=1 { t.Fatalf("每个传感器应有独立序列: %+v",trend) } } }
func TestAnnotationControlBug30(t *testing.T) { e:=newTestEnv(t); wb,_,_:=e.scaffold(); w,err:=e.svc.GetWellbore(e.ctx,wb); e.must(err); trend,err:=e.svc.GroupPressureTrend(e.ctx,w.GroupID,baseTime,baseTime.Add(time.Minute)); e.must(err); if len(trend)!=1||len(trend[0].Sensors)!=0 { t.Fatalf("无读数时不应创建序列: %+v",trend) } }
