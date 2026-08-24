package service
import("testing";"gasstorage/internal/domain")
func isolationFixture(t *testing.T)(*testEnv,*domain.Plan){e:=newTestEnv(t);wb,_,rid:=e.scaffold();st,en:=planWindow();p,_:=e.svc.SubmitPlan(e.ctx,wb,"P",domain.PlanInjection,25,st,en,rid);e.svc.NeighborCheck(e.ctx,p.ID,p.Version);p,_=e.svc.GetPlan(e.ctx,p.ID);return e,p}
func TestIsolationBadVersionRollsBackAllWrites(t *testing.T){e,p:=isolationFixture(t);_,err:=e.svc.ApplyIsolation(e.ctx,p.ID,p.Version+7,"downhole_plug","张三");if err==nil{t.Fatal("错误版本应失败")};iso,_:=e.svc.Isolations.ActiveByPlan(e.ctx,e.db,p.ID);if iso!=nil{t.Fatal("出现半提交隔离")}}
func TestAnnotationControlIsolationBadVersionRollsBackAllWrites(t *testing.T){e,p:=isolationFixture(t);iso,err:=e.svc.ApplyIsolation(e.ctx,p.ID,p.Version,"wellhead_valve","张三");if err!=nil{t.Fatal(err)};if iso==nil||iso.Status!=domain.IsolationActive{t.Fatalf("正确版本隔离异常: %+v",iso)}}
