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

func TestAnnotationBug28(t *testing.T) { e:=newTestEnv(t); rp,wb:=annotationRepair(t,e,"P28"); var before int; e.must(e.db.QueryRow("SELECT COUNT(1) FROM detection_round WHERE wellbore_id=?",wb).Scan(&before)); _,err:=e.svc.CloseRepair(e.ctx,rp.ID,rp.Version+9,"复测",15); if err==nil { t.Fatal("旧版本关闭必须失败") }; var after int; e.must(e.db.QueryRow("SELECT COUNT(1) FROM detection_round WHERE wellbore_id=?",wb).Scan(&after)); if after!=before { t.Fatalf("失败后残留复测轮次: before=%d after=%d",before,after) } }
func TestAnnotationControlBug28(t *testing.T) { e:=newTestEnv(t); rp,_:=annotationRepair(t,e,"P28C"); closed,err:=e.svc.CloseRepair(e.ctx,rp.ID,rp.Version,"复测",15); e.must(err); if closed.RetestRound==nil||closed.RetestTest==nil { t.Fatal("有效版本应创建完整复测") } }
