package service
import("testing";"gasstorage/internal/domain")
func planPageFixture(t *testing.T)(*testEnv,int64){e:=newTestEnv(t);wb,_,rid:=e.scaffold();st,en:=planWindow();for i:=0;i<4;i++{e.svc.SubmitPlan(e.ctx,wb,"P"+string(rune(65+i)),domain.PlanInjection,20,st,en,rid)};return e,wb}
func TestPlanPaginationNoDuplicate(t *testing.T){e,wb:=planPageFixture(t);a,n,_:=e.svc.ListPlans(e.ctx,wb,0,2);b,_,_:=e.svc.ListPlans(e.ctx,wb,n,2);if len(a)!=2||len(b)==0||b[0].ID<=a[1].ID{t.Fatalf("分页重复: %+v %+v",a,b)}}
func TestAnnotationControlPlanPaginationNoDuplicate(t *testing.T){e,wb:=planPageFixture(t);a,_,_:=e.svc.ListPlans(e.ctx,wb,0,2);if len(a)!=2||a[0].ID>=a[1].ID{t.Fatalf("首页顺序异常: %+v",a)}}
