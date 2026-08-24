package service

import (
	"context"
	"database/sql"
	"fmt"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// OpenRound 打开检测轮次（基线/例行/许可前）。
func (s *Service) OpenRound(ctx context.Context, wellboreID int64, reason domain.RoundReason) (*domain.DetectionRound, error) {
	if !domain.ValidReason(reason) {
		return nil, domain.InvalidArg("非法轮次原因: %s", reason)
	}
	var round *domain.DetectionRound
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		w, err := s.Wellbores.GetByID(ctx, tx, wellboreID)
		if err != nil {
			return err
		}
		if w.Status == domain.WellRegistering {
			return domain.Precondition("井筒 %d 尚未完成结构登记", wellboreID)
		}
		no, err := s.Rounds.NextRoundNo(ctx, tx, wellboreID)
		if err != nil {
			return err
		}
		round = &domain.DetectionRound{
			WellboreID: wellboreID, RoundNo: no, Reason: reason,
			Status: domain.RoundOpen, OpenedAt: s.clk.Now(),
		}
		if err := s.Rounds.Create(ctx, tx, round); err != nil {
			return err
		}
		// 井筒进入监测中。
		if w.Status == domain.WellReady {
			if err := s.Wellbores.UpdateStatus(ctx, tx, wellboreID, w.Version,
				domain.WellMonitoring, domain.FormatTime(s.clk.Now())); err != nil {
				return err
			}
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "round.open",
			Entity: "detection_round", EntityID: itoa(round.ID),
			Detail: fmt.Sprintf("打开第 %d 轮检测（%s）", no, reason),
		})
	})
	if err != nil {
		return nil, err
	}
	return round, nil
}

// ListRounds 轮次分页。
func (s *Service) ListRounds(ctx context.Context, wellboreID, cursor, limit int64) ([]domain.DetectionRound, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Rounds.ListByWellbore(ctx, s.txm.DB(), wellboreID, p)
}

// StartRoundTest 在轮次内启动阶段试验（基线或复测）。
func (s *Service) StartRoundTest(ctx context.Context, roundID int64, stageNo int, stageName string,
	target float64) (*domain.PressureTest, error) {
	return s.startTest(ctx, roundID, 0, stageNo, stageName, target)
}

// StartPlanTest 启动计划关联的分阶段试验（计划 isolated → testing）。
func (s *Service) StartPlanTest(ctx context.Context, planID, version int64, stageNo int,
	stageName string, target float64) (*domain.PressureTest, error) {
	var test *domain.PressureTest
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		plan, err := s.Plans.GetByID(ctx, tx, planID)
		if err != nil {
			return err
		}
		if plan.Status == domain.PlanIsolated {
			if err := s.Plans.TransitStatus(ctx, tx, planID, version,
				domain.PlanTesting, domain.FormatTime(s.clk.Now())); err != nil {
				return err
			}
		} else if plan.Status != domain.PlanTesting {
			return domain.StateConflict("计划 %d 当前状态 %s，禁止启动试验", planID, plan.Status)
		}
		// 许可前检测轮次：复用当前 open 的 pre_permit 轮次，否则自动打开。
		round, err := s.findOpenRound(ctx, tx, plan.WellboreID, domain.RoundPrePermit)
		if err != nil {
			return err
		}
		if round == nil {
			no, err := s.Rounds.NextRoundNo(ctx, tx, plan.WellboreID)
			if err != nil {
				return err
			}
			round = &domain.DetectionRound{
				WellboreID: plan.WellboreID, RoundNo: no, Reason: domain.RoundPrePermit,
				Status: domain.RoundOpen, OpenedAt: s.clk.Now(),
			}
			if err := s.Rounds.Create(ctx, tx, round); err != nil {
				return err
			}
		}
		if target <= 0 || target > plan.FrozenMaxPressure {
			return domain.Precondition("试验目标压力 %.3f 超出冻结阈值上限 %.3f", target, plan.FrozenMaxPressure)
		}
		test = &domain.PressureTest{
			RoundID: round.ID, PlanID: planID, StageNo: stageNo, StageName: stageName,
			TargetPressure: target, Status: domain.TestCollecting, StartedAt: s.clk.Now(),
		}
		if err := s.Tests.Create(ctx, tx, test); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "test.start",
			Entity: "pressure_test", EntityID: itoa(test.ID),
			Detail: fmt.Sprintf("计划 %s 第 %d 阶段试验启动", plan.PlanNo, stageNo),
		})
	})
	if err != nil {
		return nil, err
	}
	return test, nil
}

// startTest 通用试验启动（轮次必须 open 且可写）。
func (s *Service) startTest(ctx context.Context, roundID, planID int64, stageNo int,
	stageName string, target float64) (*domain.PressureTest, error) {
	if stageNo <= 0 {
		return nil, domain.InvalidArg("阶段号必须为正整数")
	}
	if target <= 0 {
		return nil, domain.InvalidArg("试验目标压力必须为正数")
	}
	var test *domain.PressureTest
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		round, err := s.Rounds.GetByID(ctx, tx, roundID)
		if err != nil {
			return err
		}
		if !round.Writable() {
			return domain.StateConflict("轮次 %d 状态 %s，证据只读，禁止写入", roundID, round.Status)
		}
		test = &domain.PressureTest{
			RoundID: roundID, PlanID: planID, StageNo: stageNo, StageName: stageName,
			TargetPressure: target, Status: domain.TestCollecting, StartedAt: s.clk.Now(),
		}
		if err := s.Tests.Create(ctx, tx, test); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "test.start",
			Entity: "pressure_test", EntityID: itoa(test.ID),
			Detail: fmt.Sprintf("轮次 %d 第 %d 阶段试验启动", roundID, stageNo),
		})
	})
	if err != nil {
		return nil, err
	}
	return test, nil
}

// findOpenRound 查找井筒当前 open 的指定原因轮次。
func (s *Service) findOpenRound(ctx context.Context, q store.Querier,
	wellboreID int64, reason domain.RoundReason) (*domain.DetectionRound, error) {
	rounds, _, err := s.Rounds.ListByWellbore(ctx, q, wellboreID, domain.PageParams{Cursor: 0, Limit: 200})
	if err != nil {
		return nil, err
	}
	for i := range rounds {
		if rounds[i].Status == domain.RoundOpen && rounds[i].Reason == reason {
			return &rounds[i], nil
		}
	}
	return nil, nil
}

// GetTest 查询试验。
func (s *Service) GetTest(ctx context.Context, id int64) (*domain.PressureTest, error) {
	return s.Tests.GetByID(ctx, s.txm.DB(), id)
}

// AddReadingsResult 读数上报结果。
type AddReadingsResult struct {
	Accepted  int     `json:"accepted"`
	Duplicate int     `json:"duplicate"`
	Late      int     `json:"late"`
	IDs       []int64 `json:"ids"`
}

// AddReadings 批量上报压力读数。
// 规则：试验采集中时传感器必须在役；试验已封存或许可已签发后到达的读数
// 登记 is_late=true，不触发任何重评估、不覆盖已签发许可；
// (test, sensor, stage, measured_at) 唯一约束保证重复上报幂等。
func (s *Service) AddReadings(ctx context.Context, testID int64, inputs []domain.ReadingInput) (*AddReadingsResult, error) {
	if len(inputs) == 0 {
		return nil, domain.InvalidArg("读数批次不能为空")
	}
	if len(inputs) > 500 {
		return nil, domain.InvalidArg("单批读数不得超过 500 条")
	}
	for _, in := range inputs {
		if err := in.Validate(); err != nil {
			return nil, err
		}
	}
	result := &AddReadingsResult{}
	result.IDs = make([]int64, 0)
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		test, err := s.Tests.GetByID(ctx, tx, testID)
		if err != nil {
			return err
		}
		round, err := s.Rounds.GetByID(ctx, tx, test.RoundID)
		if err != nil {
			return err
		}
		if round.Status == domain.RoundSuperseded {
			return domain.StateConflict("轮次 %d 已被取代，证据只读，禁止写入读数", round.ID)
		}
		// 迟到判定：试验已封存，或计划许可已签发。
		late := test.Status != domain.TestCollecting
		if !late && test.PlanID > 0 {
			perm, err := s.Permits.GetByPlan(ctx, tx, test.PlanID)
			if err != nil {
				return err
			}
			if perm != nil {
				late = true
			}
		}
		seq, err := s.Readings.MaxSeq(ctx, tx, testID)
		if err != nil {
			return err
		}
		for _, in := range inputs {
			if in.StageNo != test.StageNo {
				return domain.InvalidArg("读数阶段 %d 与试验阶段 %d 不一致", in.StageNo, test.StageNo)
			}
			sensor, err := s.Sensors.GetByCode(ctx, tx, in.SensorCode)
			if err != nil {
				return err
			}
			if sensor.WellboreID != round.WellboreID && sensor.Status == domain.SensorPending {
				return domain.InvalidArg("传感器 %s 不属于轮次所在井筒", in.SensorCode)
			}
			if !late && sensor.Status != domain.SensorActive {
				return domain.Precondition("传感器 %s 状态 %s，无采集资格", sensor.Code, sensor.Status)
			}
			seq++
			rd := &domain.PressureReading{
				TestID: testID, RoundID: round.ID, SensorID: sensor.ID, StageNo: in.StageNo,
				PressureMPa: in.PressureMPa, MeasuredAt: in.MeasuredAt, Seq: seq,
				ReceivedAt: s.clk.Now(), IsLate: late, CreatedAt: s.clk.Now(),
			}
			inserted, err := s.Readings.Insert(ctx, tx, rd)
			if err != nil {
				return err
			}
			switch {
			case !inserted:
				result.Duplicate++
				seq--
			case late:
				result.Late++
				result.IDs = append(result.IDs, rd.ID)
			default:
				result.Accepted++
				result.IDs = append(result.IDs, rd.ID)
			}
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "reading.add",
			Entity: "pressure_test", EntityID: itoa(testID),
			Detail: fmt.Sprintf("读数上报：接受 %d，迟到 %d，重复 %d", result.Accepted, result.Late, result.Duplicate),
		})
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// ListReadings 读数稳定分页。
func (s *Service) ListReadings(ctx context.Context, testID, cursor, limit int64) ([]domain.PressureReading, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Readings.PageByTest(ctx, s.txm.DB(), testID, p)
}
