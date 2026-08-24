package service
import("testing";"gasstorage/internal/domain")
func TestLatestPublishedRuleControlsCorrosion(t *testing.T){e:=newTestEnv(t);wb,_,_:=e.scaffold();r,_:=e.svc.CreateRule(e.ctx,"R2","严格",30,5,2,10,1,60);e.svc.PublishRule(e.ctx,r.ID,1);c,err:=e.svc.CreateCorrosion(e.ctx,wb,0,"ultrasonic",20,baseTime,"R2");if err!=nil{t.Fatal(err)};if c.Conclusion!=domain.CorrosionFail{t.Fatalf("未使用最新阈值: %+v",c)}}
func TestAnnotationControlLatestPublishedRuleControlsCorrosion(t *testing.T){e:=newTestEnv(t);wb,_,_:=e.scaffold();c,err:=e.svc.CreateCorrosion(e.ctx,wb,0,"ultrasonic",20,baseTime,"ONLY");if err!=nil{t.Fatal(err)};if c.Conclusion!=domain.CorrosionPass{t.Fatalf("单一规则结论异常: %+v",c)}}
