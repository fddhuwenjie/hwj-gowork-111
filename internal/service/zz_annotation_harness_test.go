package service
import("testing";"time";"gasstorage/internal/domain")
func trendFixture(t *testing.T,values []float64)[]TrendPoint{e:=newTestEnv(t);wb,_,_:=e.scaffold();r,_:=e.svc.OpenRound(e.ctx,wb,domain.RoundBaseline);tt,_:=e.svc.StartRoundTest(e.ctx,r.ID,1,"基线",15);for i,v:=range values{e.svc.AddReadings(e.ctx,tt.ID,[]domain.ReadingInput{{SensorCode:"P1",StageNo:1,PressureMPa:v,MeasuredAt:baseTime.Add(time.Duration(i)*time.Hour)}})};o,err:=e.svc.GroupPressureTrend(e.ctx,1,baseTime.Add(-time.Hour),baseTime.Add(4*time.Hour));if err!=nil||len(o)==0{t.Fatalf("趋势失败: %+v %v",o,err)};return o[0].Sensors[0].Points}
func TestGroupTrendChronological(t *testing.T){p:=trendFixture(t,[]float64{10,12,14});if len(p)!=3||p[0].PressureMPa!=10{t.Fatalf("趋势顺序错误: %+v",p)}}
func TestAnnotationControlGroupTrendChronological(t *testing.T){p:=trendFixture(t,[]float64{11});if len(p)!=1||p[0].PressureMPa!=11{t.Fatalf("单点趋势异常: %+v",p)}}
