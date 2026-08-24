package httpx

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"gasstorage/internal/applog"
	"gasstorage/internal/domain"
	"gasstorage/internal/repo"
	"gasstorage/internal/service"
)

// Server HTTP 服务封装。
type Server struct {
	httpServer *http.Server
	log        *applog.Logger
}

// errInvalidTime 时间查询参数错误。
func errInvalidTime(name, v string) error {
	return domain.InvalidArg("查询参数 %s 时间非法（需 RFC3339）: %q", name, v)
}

// NewServer 组装路由与中间件。
func NewServer(port int, svc *service.Service, db *sql.DB, log *applog.Logger) *Server {
	SetInternalErrorLogger(func(r *http.Request, err error) {
		log.ErrorContext(r.Context(), "内部错误", "path", r.URL.Path, "error", err)
	})
	h := NewHandlers(svc)
	r := NewRouter()

	// 健康检查。
	r.Handle("GET /healthz", func(w http.ResponseWriter, req *http.Request) {
		ctx, cancel := context.WithTimeout(req.Context(), 2*time.Second)
		defer cancel()
		if err := db.PingContext(ctx); err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unhealthy"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	})

	// 资产建档。
	r.Handle("POST /api/v1/sites", h.createSite)
	r.Handle("GET /api/v1/sites", h.listSites)
	r.Handle("GET /api/v1/sites/{id}", h.getSite)
	r.Handle("PATCH /api/v1/sites/{id}", h.updateSite)
	r.Handle("POST /api/v1/sites/{id}/groups", h.createGroup)
	r.Handle("GET /api/v1/groups", h.listGroups)
	r.Handle("GET /api/v1/groups/{id}", h.getGroup)
	r.Handle("GET /api/v1/groups/{id}/pressure-trend", h.groupPressureTrend)
	r.Handle("POST /api/v1/groups/{id}/wellbores", h.createWellbore)
	r.Handle("GET /api/v1/wellbores", h.listWellbores)
	r.Handle("GET /api/v1/wellbores/{id}", h.getWellbore)
	r.Handle("POST /api/v1/wellbores/{id}/casings", h.createCasing)
	r.Handle("GET /api/v1/wellbores/{id}/casings", h.listCasings)
	r.Handle("POST /api/v1/wellbores/{id}/structure/complete", h.completeStructure)
	r.Handle("GET /api/v1/wellbores/{id}/snapshots", h.listSnapshots)
	r.Handle("GET /api/v1/wellbores/{id}/precondition-gaps", h.preconditionGaps)
	r.Handle("GET /api/v1/wellbores/{id}/evidence-gaps", h.evidenceGaps)

	// 传感器与腐蚀。
	r.Handle("POST /api/v1/wellbores/{id}/sensors", h.createSensor)
	r.Handle("GET /api/v1/sensors", h.listSensors)
	r.Handle("GET /api/v1/sensors/{id}", h.getSensor)
	r.Handle("POST /api/v1/sensors/{id}/calibrate", h.calibrateSensor)
	r.Handle("POST /api/v1/wellbores/{id}/corrosion-inspections", h.createCorrosion)
	r.Handle("GET /api/v1/wellbores/{id}/corrosion-inspections", h.listCorrosions)

	// 规则与轮次。
	r.Handle("POST /api/v1/rule-versions", h.createRule)
	r.Handle("GET /api/v1/rule-versions", h.listRules)
	r.Handle("POST /api/v1/rule-versions/{id}/publish", h.publishRule)
	r.Handle("POST /api/v1/wellbores/{id}/rounds", h.openRound)
	r.Handle("GET /api/v1/wellbores/{id}/rounds", h.listRounds)

	// 计划与隔离。
	r.Handle("POST /api/v1/wellbores/{id}/plans", h.submitPlan)
	r.Handle("GET /api/v1/plans", h.listPlans)
	r.Handle("GET /api/v1/plans/{id}", h.getPlan)
	r.Handle("POST /api/v1/plans/{id}/neighbor-check", h.neighborCheck)
	r.Handle("GET /api/v1/plans/{id}/conflicts", h.planConflicts)
	r.Handle("POST /api/v1/plans/{id}/isolations", h.applyIsolation)
	r.Handle("POST /api/v1/isolations/{id}/release", h.releaseIsolation)

	// 压力试验与读数。
	r.Handle("POST /api/v1/plans/{id}/tests", h.startPlanTest)
	r.Handle("POST /api/v1/rounds/{id}/tests", h.startRoundTest)
	r.Handle("GET /api/v1/tests/{id}", h.getTest)
	r.Handle("POST /api/v1/tests/{id}/readings", h.addReadings)
	r.Handle("GET /api/v1/tests/{id}/readings", h.listReadings)
	r.Handle("POST /api/v1/tests/{id}/seal", h.sealTest)

	// 异常与维修。
	r.Handle("GET /api/v1/anomalies", h.listAnomalies)
	r.Handle("GET /api/v1/anomalies/{id}", h.getAnomaly)
	r.Handle("POST /api/v1/anomalies/{id}/locate", h.locateAnomaly)
	r.Handle("POST /api/v1/anomalies/{id}/close", h.closeAnomaly)
	r.Handle("POST /api/v1/anomalies/{id}/repairs", h.createRepair)
	r.Handle("GET /api/v1/repairs", h.listRepairs)
	r.Handle("GET /api/v1/repairs/{id}", h.getRepair)
	r.Handle("POST /api/v1/repairs/{id}/finish", h.finishRepair)
	r.Handle("POST /api/v1/repairs/{id}/close", h.closeRepair)

	// 复核与许可。
	r.Handle("POST /api/v1/plans/{id}/review", h.reviewPlan)
	r.Handle("POST /api/v1/plans/{id}/permit", h.issuePermit)
	r.Handle("GET /api/v1/permits", h.listPermits)
	r.Handle("GET /api/v1/permits/{id}", h.getPermit)
	r.Handle("POST /api/v1/permits/{id}/revoke", h.revokePermit)

	// 后台作业记录。
	r.Handle("GET /api/v1/jobs", h.listJobs)

	// 中间件链：幂等 → 日志 → 恢复。
	var handler http.Handler = r
	handler = loggingMiddleware(log, handler)
	handler = recoveryMiddleware(log, handler)
	handler = idempotencyMiddleware(repo.NewIdemRepo(), db, handler)

	return &Server{
		httpServer: &http.Server{
			Addr:              fmt.Sprintf(":%d", port),
			Handler:           handler,
			ReadHeaderTimeout: 10 * time.Second,
		},
		log: log,
	}
}

// Start 启动监听（阻塞）。
func (s *Server) Start() error {
	s.log.InfoContext(context.Background(), "HTTP 服务启动", "addr", s.httpServer.Addr)
	if err := s.httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Shutdown 优雅关闭。
func (s *Server) Shutdown(ctx context.Context) error {
	s.log.InfoContext(ctx, "HTTP 服务优雅关闭中")
	return s.httpServer.Shutdown(ctx)
}
