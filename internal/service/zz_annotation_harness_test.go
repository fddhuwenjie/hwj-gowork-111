package service
import("testing";"gasstorage/internal/domain")
func corrosionFixture(t *testing.T)(*testEnv,int64,int64){e:=newTestEnv(t);site,_:=e.svc.CreateSite(e.ctx,"D","占位","");g,_:=e.svc.CreateGroup(e.ctx,site.ID,"DG","占位组");e.svc.CreateWellbore(e.ctx,g.ID,"D1","占位井",domain.WellInjection,domain.RiskLow,100);wb,_,_:=e.scaffold();r,_:=e.svc.OpenRound(e.ctx,wb,domain.RoundBaseline);return e,wb,r.ID}
func TestCorrosionKeepsOwningWellbore(t *testing.T){e,wb,rid:=corrosionFixture(t);c,err:=e.svc.CreateCorrosion(e.ctx,wb,rid,"eddy_current",10,baseTime," R-PAD ");if err!=nil{t.Fatal(err)};if c.WellboreID!=wb{t.Fatalf("归属错配: %+v",c)}}
func TestAnnotationControlCorrosionKeepsOwningWellbore(t *testing.T){e,wb,rid:=corrosionFixture(t);c,err:=e.svc.CreateCorrosion(e.ctx,wb,rid,"eddy_current",10,baseTime,"R-PLAIN");if err!=nil{t.Fatal(err)};if c.WellboreID!=wb{t.Fatalf("普通报告归属异常: %+v",c)}}
