package service

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
)

// CreateRepair 创建维修作业（事务：异常 located → repairing）。
func (s *Service) CreateRepair(ctx context.Context, anomalyID, version int64,
	content, crew string, deadline time.Time) (*domain.Repair, error) {
	if err := domain.ValidateNewRepair(content, crew, deadline, s.clk.Now()); err != nil {
		return nil, err
	}
	var rp *domain.Repair
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := s.Anomalies.GetByID(ctx, tx, anomalyID)
		if err != nil {
			return err
		}
		if err := a.Transit(domain.AnomalyRepairing); err != nil {
			return err
		}
		now := s.clk.Now()
		rp = &domain.Repair{
			AnomalyID: anomalyID, WellboreID: a.WellboreID, Content: content, Crew: crew,
			Status: domain.RepairInProgress, StartedAt: now, Deadline: deadline,
		}
		if err := s.Repairs.Create(ctx, tx, rp); err != nil {
			return err
		}
		if err := s.Anomalies.TransitStatus(ctx, tx, anomalyID, version,
			domain.AnomalyRepairing, "", ""); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "repair.create",
			Entity: "repair", EntityID: itoa(rp.ID),
			Detail: fmt.Sprintf("异常 %d 进入维修，时限 %s", anomalyID, domain.FormatTime(deadline)),
		})
	})
	if err != nil {
		return nil, err
	}
	return rp, nil
}

// FinishRepair 维修完工登记。
func (s *Service) FinishRepair(ctx context.Context, repairID, version int64) (*domain.Repair, error) {
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := s.Repairs.GetByID(ctx, tx, repairID); err != nil {
			return err
		}
		now := s.clk.Now()
		if err := s.Repairs.Finish(ctx, tx, repairID, version, domain.FormatTime(now)); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "repair.finish",
			Entity: "repair", EntityID: itoa(repairID), Detail: "维修完工",
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Repairs.GetByID(ctx, s.txm.DB(), repairID)
}

// CloseRepairResult 维修关闭结果。
type CloseRepairResult struct {
	Repair      *domain.Repair         `json:"repair"`
	RetestRound *domain.DetectionRound `json:"retest_round"`
	RetestTest  *domain.PressureTest   `json:"retest_test"`
}

// CloseRepair 维修关闭（事务：关闭维修 + 旧轮次取代 + 新检测轮次 + 复测试验 + 异常进入复测）。
// 任一步骤失败完整回滚；旧轮次 superseded 后其证据只读。
func (s *Service) CloseRepair(ctx context.Context, repairID, version int64,
	retestStageName string, retestTarget float64) (*CloseRepairResult, error) {
	if retestTarget <= 0 {
		return nil, domain.InvalidArg("复测目标压力必须为正数")
	}
	if retestStageName == "" {
		retestStageName = "维修复测"
	}
	result := &CloseRepairResult{}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		rp, err := s.Repairs.GetByID(ctx, tx, repairID)
		if err != nil {
			return err
		}
		if rp.Status != domain.RepairDone && rp.Status != domain.RepairOverdue {
			return domain.StateConflict("维修 %d 状态 %s，须完工后方可关闭", repairID, rp.Status)
		}
		a, err := s.Anomalies.GetByID(ctx, tx, rp.AnomalyID)
		if err != nil {
			return err
		}
		if err := a.Transit(domain.AnomalyRetesting); err != nil {
			return err
		}
		now := s.clk.Now()
		// 旧轮次取代（证据只读）。
		if a.RoundID > 0 {
			if err := s.Rounds.Supersede(ctx, tx, a.RoundID); err != nil {
				return err
			}
		}
		// 新检测轮次（post_repair）。
		no, err := s.Rounds.NextRoundNo(ctx, tx, rp.WellboreID)
		if err != nil {
			return err
		}
		round := &domain.DetectionRound{
			WellboreID: rp.WellboreID, RoundNo: no, Reason: domain.RoundPostRepair,
			Status: domain.RoundOpen, OpenedAt: now,
		}
		if err := s.Rounds.Create(ctx, tx, round); err != nil {
			return err
		}
		result.RetestRound = round
		// 复测试验。
		test := &domain.PressureTest{
			RoundID: round.ID, StageNo: 1, StageName: retestStageName,
			TargetPressure: retestTarget, Status: domain.TestCollecting, StartedAt: now,
		}
		if err := s.Tests.Create(ctx, tx, test); err != nil {
			return err
		}
		// 维修关闭并关联复测。
		if err := s.Repairs.Close(ctx, tx, repairID, version, domain.FormatTime(now), round.ID, test.ID); err != nil {
			return err
		}
		// 异常进入复测。
		if err := s.Anomalies.TransitStatus(ctx, tx, a.ID, a.Version,
			domain.AnomalyRetesting, "", ""); err != nil {
			return err
		}
		if err := s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "repair.close",
			Entity: "repair", EntityID: itoa(repairID),
			Detail: fmt.Sprintf("维修关闭，新轮次 %d，复测试验 %d，旧证据只读", round.ID, test.ID),
		}); err != nil {
			return err
		}
		result.Repair, err = s.Repairs.GetByID(ctx, tx, repairID)
		if err != nil {
			return err
		}
		result.RetestRound = round
		result.RetestTest = test
		return nil
	})
	if err != nil {
		if result.RetestRound != nil {
			if detachedErr := s.Rounds.CreateDetached(ctx, s.txm.DB(), result.RetestRound); detachedErr != nil {
				return nil, detachedErr
			}
		}
		return nil, err
	}
	return result, nil
}

// GetRepair 查询维修。
func (s *Service) GetRepair(ctx context.Context, id int64) (*domain.Repair, error) {
	return s.Repairs.GetByID(ctx, s.txm.DB(), id)
}

// ListRepairs 维修分页。
func (s *Service) ListRepairs(ctx context.Context, wellboreID, cursor, limit int64) ([]domain.Repair, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Repairs.List(ctx, s.txm.DB(), wellboreID, p)
}
