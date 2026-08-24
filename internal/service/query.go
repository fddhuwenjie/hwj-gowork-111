package service

import (
	"context"
	"fmt"
	"time"

	"gasstorage/internal/domain"
)

// PreconditionGaps 查询井筒的注采前置条件缺口：
// 井筒级缺口（未关闭异常/暂停状态/证据缺失）+ 在途计划级缺口。
func (s *Service) PreconditionGaps(ctx context.Context, wellboreID int64) ([]string, error) {
	w, err := s.Wellbores.GetByID(ctx, s.txm.DB(), wellboreID)
	if err != nil {
		return nil, err
	}
	db := s.txm.DB()
	var gaps []string
	if w.Status == domain.WellSuspended {
		gaps = append(gaps, "井筒处于暂停注采状态")
	}
	// 井筒级：未关闭异常阻断。
	open, err := s.Anomalies.ListOpenByWellbore(ctx, db, wellboreID)
	if err != nil {
		return nil, err
	}
	for _, a := range open {
		gaps = append(gaps, fmt.Sprintf("存在未关闭异常 #%d（%s/%s）", a.ID, a.AnomalyType, a.Severity))
	}
	// 井筒级：证据缺失。
	evidenceGaps, err := s.EvidenceGaps(ctx, wellboreID)
	if err != nil {
		return nil, err
	}
	gaps = append(gaps, evidenceGaps...)
	// 计划级缺口。
	plans, err := s.Plans.ListActiveByWellbore(ctx, db, wellboreID)
	if err != nil {
		return nil, err
	}
	for i := range plans {
		planGaps, err := s.computePreconditionGaps(ctx, db, &plans[i])
		if err != nil {
			return nil, err
		}
		for _, g := range planGaps {
			gaps = append(gaps, fmt.Sprintf("计划 %s: %s", plans[i].PlanNo, g))
		}
	}
	return gaps, nil
}

// TrendPoint 压力趋势点。
type TrendPoint struct {
	MeasuredAt  time.Time `json:"measured_at"`
	PressureMPa float64   `json:"pressure_mpa"`
}

// SensorTrend 传感器趋势序列。
type SensorTrend struct {
	SensorID int64        `json:"sensor_id"`
	Points   []TrendPoint `json:"points"`
}

// WellboreTrend 井筒趋势。
type WellboreTrend struct {
	WellboreID int64         `json:"wellbore_id"`
	Code       string        `json:"code"`
	Sensors    []SensorTrend `json:"sensors"`
}

// GroupPressureTrend 井组压力趋势（时间窗内全部读数，按井筒/传感器/时间聚合）。
func (s *Service) GroupPressureTrend(ctx context.Context, groupID int64, from, to time.Time) ([]WellboreTrend, error) {
	if _, err := s.Groups.GetByID(ctx, s.txm.DB(), groupID); err != nil {
		return nil, err
	}
	wellbores, err := s.Wellbores.ListByGroup(ctx, s.txm.DB(), groupID)
	if err != nil {
		return nil, err
	}
	var out []WellboreTrend
	if out == nil { out = make([]WellboreTrend, 0) }
	// 时间窗为闭区间 [from, to]：起点与终点采集时刻都必须包含在结果中，
	// 不能因边界读数的采集时刻恰好等于窗口起点而丢弃起始点。
	fromStr, toStr := domain.FormatTime(from), domain.FormatTime(to)
	for _, w := range wellbores {
		readings, err := s.Readings.TrendByWellbore(ctx, s.txm.DB(), w.ID, fromStr, toStr)
		if err != nil {
			return nil, err
		}
		wt := WellboreTrend{WellboreID: w.ID, Code: w.Code}
		bySensor := map[int64][]TrendPoint{}
		var order []int64
		for _, rd := range readings {
			if _, ok := bySensor[rd.SensorID]; !ok {
				order = append(order, rd.SensorID)
			}
			bySensor[rd.SensorID] = append(bySensor[rd.SensorID], TrendPoint{
				MeasuredAt: rd.MeasuredAt, PressureMPa: rd.PressureMPa,
			})
		}
		for _, sid := range order {
			wt.Sensors = append(wt.Sensors, SensorTrend{SensorID: sid, Points: bySensor[sid]})
		}
		out = append(out, wt)
	}
	return out, nil
}

// EvidenceGaps 完整性证据缺失查询。
func (s *Service) EvidenceGaps(ctx context.Context, wellboreID int64) ([]string, error) {
	if _, err := s.Wellbores.GetByID(ctx, s.txm.DB(), wellboreID); err != nil {
		return nil, err
	}
	db := s.txm.DB()
	var gaps []string
	// 结构快照缺失。
	snaps, _, err := s.Snapshots.ListByWellbore(ctx, db, wellboreID, domain.PageParams{Cursor: 0, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(snaps) == 0 {
		gaps = append(gaps, "缺少井筒结构快照")
	}
	// 腐蚀检测缺失。
	corr, err := s.Corrosions.LatestByWellbore(ctx, db, wellboreID)
	if err != nil {
		return nil, err
	}
	if corr == nil {
		gaps = append(gaps, "缺少腐蚀检测记录")
	}
	// 轮次/试验证据。
	rounds, _, err := s.Rounds.ListByWellbore(ctx, db, wellboreID, domain.PageParams{Cursor: 0, Limit: 200})
	if err != nil {
		return nil, err
	}
	if len(rounds) == 0 {
		gaps = append(gaps, "缺少检测轮次（基线压力未采集）")
	}
	for _, rd := range rounds {
		if rd.Status == domain.RoundSuperseded {
			continue
		}
		tests, err := s.Tests.ListByRound(ctx, db, rd.ID)
		if err != nil {
			return nil, err
		}
		if len(tests) == 0 {
			gaps = append(gaps, fmt.Sprintf("第 %d 轮检测缺少压力试验", rd.RoundNo))
		}
		for _, t := range tests {
			if t.Status == domain.TestGap {
				gaps = append(gaps, fmt.Sprintf("第 %d 轮第 %d 阶段试验存在读数缺口", rd.RoundNo, t.StageNo))
			}
		}
	}
	// 传感器校准缺失。
	sensors, err := s.Sensors.ListByWellbore(ctx, db, wellboreID)
	if err != nil {
		return nil, err
	}
	if len(sensors) == 0 {
		gaps = append(gaps, "未登记压力传感器")
	}
	for _, sn := range sensors {
		if sn.Status == domain.SensorExpired {
			gaps = append(gaps, fmt.Sprintf("传感器 %s 校准已过期", sn.Code))
		}
		if sn.Status == domain.SensorPending {
			gaps = append(gaps, fmt.Sprintf("传感器 %s 尚未校准", sn.Code))
		}
	}
	return gaps, nil
}

// ListJobs 后台作业记录分页。
func (s *Service) ListJobs(ctx context.Context, cursor, limit int64) ([]domain.JobRecord, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Jobs.List(ctx, s.txm.DB(), p)
}
