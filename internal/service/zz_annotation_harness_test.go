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

func TestAnnotationBug24(t *testing.T) { e:=newTestEnv(t); wb,_,_:=e.scaffold(); old,err:=e.svc.OpenRound(e.ctx,wb,domain.RoundBaseline); e.must(err); _,err=e.db.Exec("UPDATE detection_round SET status='superseded' WHERE id=?",old.ID); e.must(err); current,err:=e.svc.OpenRound(e.ctx,wb,domain.RoundScheduled); e.must(err); _,err=e.svc.StartRoundTest(e.ctx,current.ID,1,"当前证据",15); e.must(err); gaps,err:=e.svc.EvidenceGaps(e.ctx,wb); e.must(err); for _,g:=range gaps { if strings.Contains(g,"第 1 轮") { t.Fatalf("被取代轮次不应形成当前缺口: %v",gaps) } } }
func TestAnnotationControlBug24(t *testing.T) { e:=newTestEnv(t); wb,_,_:=e.scaffold(); rd,err:=e.svc.OpenRound(e.ctx,wb,domain.RoundScheduled); e.must(err); gaps,err:=e.svc.EvidenceGaps(e.ctx,wb); e.must(err); found:=false; for _,g:=range gaps { found=found||strings.Contains(g,fmt.Sprintf("第 %d 轮检测缺少压力试验",rd.RoundNo)) }; if !found { t.Fatalf("当前空轮次应报告缺口: %v",gaps) } }
