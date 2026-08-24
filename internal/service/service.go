// Package service 业务编排层：在事务边界内组合仓储与领域规则。
package service

import (
	"gasstorage/internal/applog"
	"gasstorage/internal/audit"
	"gasstorage/internal/clock"
	"gasstorage/internal/repo"
	"gasstorage/internal/store"
)

// Service 聚合全部业务能力。
type Service struct {
	txm   *store.TxManager
	clk   clock.Clock
	audit *audit.Recorder
	log   *applog.Logger

	Sites      *repo.SiteRepo
	Groups     *repo.GroupRepo
	Wellbores  *repo.WellboreRepo
	Casings    *repo.CasingRepo
	Sensors    *repo.SensorRepo
	Corrosions *repo.CorrosionRepo
	Rules      *repo.RuleRepo
	Rounds     *repo.RoundRepo
	Snapshots  *repo.SnapshotRepo
	Plans      *repo.PlanRepo
	Isolations *repo.IsolationRepo
	Tests      *repo.TestRepo
	Readings   *repo.ReadingRepo
	Anomalies  *repo.AnomalyRepo
	Repairs    *repo.RepairRepo
	Permits    *repo.PermitRepo
	Idem       *repo.IdemRepo
	Jobs       *repo.JobRepo
}

// New 组装服务。
func New(txm *store.TxManager, clk clock.Clock, logger *applog.Logger) *Service {
	return &Service{
		txm:        txm,
		clk:        clk,
		audit:      audit.NewRecorder(),
		log:        logger,
		Sites:      repo.NewSiteRepo(),
		Groups:     repo.NewGroupRepo(),
		Wellbores:  repo.NewWellboreRepo(),
		Casings:    repo.NewCasingRepo(),
		Sensors:    repo.NewSensorRepo(),
		Corrosions: repo.NewCorrosionRepo(),
		Rules:      repo.NewRuleRepo(),
		Rounds:     repo.NewRoundRepo(),
		Snapshots:  repo.NewSnapshotRepo(),
		Plans:      repo.NewPlanRepo(),
		Isolations: repo.NewIsolationRepo(),
		Tests:      repo.NewTestRepo(),
		Readings:   repo.NewReadingRepo(),
		Anomalies:  repo.NewAnomalyRepo(),
		Repairs:    repo.NewRepairRepo(),
		Permits:    repo.NewPermitRepo(),
		Idem:       repo.NewIdemRepo(),
		Jobs:       repo.NewJobRepo(),
	}
}

// Tx 暴露事务管理器（后台作业使用）。
func (s *Service) Tx() *store.TxManager { return s.txm }

// Clock 暴露时钟。
func (s *Service) Clock() clock.Clock { return s.clk }
