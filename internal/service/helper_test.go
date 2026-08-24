package service

import (
	"context"
	"database/sql"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"gasstorage/internal/applog"
	"gasstorage/internal/clock"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// testEnv 测试环境：真实临时 SQLite 文件 + 可控时钟。
type testEnv struct {
	t   *testing.T
	db  *sql.DB
	clk *clock.Fake
	svc *Service
	ctx context.Context
}

// baseTime 测试基准时间。
var baseTime = time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)

// newTestEnv 创建测试环境。
func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	ctx := context.Background()
	if err := store.Migrate(ctx, db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	clk := clock.NewFake(baseTime)
	logger := applog.New(slog.LevelError)
	svc := New(store.NewTxManager(db), clk, logger)
	t.Cleanup(func() { db.Close() })
	return &testEnv{t: t, db: db, clk: clk, svc: svc, ctx: ctx}
}

// must 断言无错误。
func (e *testEnv) must(err error) {
	e.t.Helper()
	if err != nil {
		e.t.Fatalf("意外错误: %v", err)
	}
}

// scaffold 搭建基础资产：储气库→井组→井筒→套管→结构完成→传感器校准→规则发布。
func (e *testEnv) scaffold() (wellboreID, sensorID, ruleID int64) {
	e.t.Helper()
	site, err := e.svc.CreateSite(e.ctx, "S1", "华储一库", "华北")
	e.must(err)
	grp, err := e.svc.CreateGroup(e.ctx, site.ID, "G1", "一组")
	e.must(err)
	wb, err := e.svc.CreateWellbore(e.ctx, grp.ID, "W1", "一井",
		domain.WellDual, domain.RiskMedium, 2500)
	e.must(err)
	_, err = e.svc.AddCasing(e.ctx, wb.ID, 1, "生产套管", 177.8, 8.05, 0, 2400, "N80")
	e.must(err)
	_, err = e.svc.CompleteStructure(e.ctx, wb.ID, 1)
	e.must(err)
	sn, err := e.svc.CreateSensor(e.ctx, wb.ID, "P1", "wellhead", 0, 40, 0.5)
	e.must(err)
	// 校准覆盖计划窗口 [2026-09-01, 2026-09-30] 与压力区间 [5, 30]。
	_, err = e.svc.CalibrateSensor(e.ctx, sn.ID, 1,
		baseTime, 365, 0, 40, 5, 30,
		time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC))
	e.must(err)
	rv, err := e.svc.CreateRule(e.ctx, "RV1", "规则v1", 30, 5, 2, 40, 2, 60)
	e.must(err)
	_, err = e.svc.PublishRule(e.ctx, rv.ID, 1)
	e.must(err)
	_, err = e.svc.CreateCorrosion(e.ctx, wb.ID, 0, "ultrasonic", 10, baseTime, "RPT-1")
	e.must(err)
	return wb.ID, sn.ID, rv.ID
}

// planWindow 计划窗口。
func planWindow() (time.Time, time.Time) {
	return time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 9, 30, 0, 0, 0, 0, time.UTC)
}

// submitReadyPlan 申报→校核→隔离，返回计划。
func (e *testEnv) submitReadyPlan(wellboreID, ruleID int64, planNo string) *domain.Plan {
	e.t.Helper()
	start, end := planWindow()
	plan, err := e.svc.SubmitPlan(e.ctx, wellboreID, planNo, domain.PlanInjection, 25, start, end, ruleID)
	e.must(err)
	_, err = e.svc.NeighborCheck(e.ctx, plan.ID, plan.Version)
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	_, err = e.svc.ApplyIsolation(e.ctx, plan.ID, plan.Version, "wellhead_valve", "张三")
	e.must(err)
	plan, err = e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	return plan
}

// runStage 启动阶段试验、上报读数并封存。
func (e *testEnv) runStage(plan *domain.Plan, stageNo int, target, pressure float64, measuredAt time.Time) {
	e.t.Helper()
	plan, err := e.svc.GetPlan(e.ctx, plan.ID)
	e.must(err)
	test, err := e.svc.StartPlanTest(e.ctx, plan.ID, plan.Version, stageNo, "阶段", target)
	e.must(err)
	_, err = e.svc.AddReadings(e.ctx, test.ID, []domain.ReadingInput{
		{SensorCode: "P1", StageNo: stageNo, PressureMPa: pressure, MeasuredAt: measuredAt},
	})
	e.must(err)
	_, err = e.svc.SealTest(e.ctx, test.ID, test.Version)
	e.must(err)
}
