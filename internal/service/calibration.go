package service

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// CreateSensor 传感器登记。
func (s *Service) CreateSensor(ctx context.Context, wellboreID int64, code, position string,
	rmin, rmax, acc float64) (*domain.Sensor, error) {
	if err := domain.ValidateNewSensor(code, position, rmin, rmax, acc); err != nil {
		return nil, err
	}
	if _, err := s.Wellbores.GetByID(ctx, s.txm.DB(), wellboreID); err != nil {
		return nil, err
	}
	sn := &domain.Sensor{
		WellboreID: wellboreID, Code: code, Position: position,
		RangeMinMPa: rmin, RangeMaxMPa: rmax, AccuracyPct: acc,
		Status: domain.SensorPending, CreatedAt: s.clk.Now(), UpdatedAt: s.clk.Now(),
	}
	if err := s.Sensors.Create(ctx, s.txm.DB(), sn); err != nil {
		return nil, err
	}
	return sn, nil
}

// GetSensor 查询传感器。
func (s *Service) GetSensor(ctx context.Context, id int64) (*domain.Sensor, error) {
	return s.Sensors.GetByID(ctx, s.txm.DB(), id)
}

// ListSensors 传感器分页。
func (s *Service) ListSensors(ctx context.Context, cursor, limit int64) ([]domain.Sensor, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Sensors.List(ctx, s.txm.DB(), p)
}

// CalibrateSensor 传感器校准：校准量程与有效期必须覆盖整个检测区间。
func (s *Service) CalibrateSensor(ctx context.Context, sensorID, version int64,
	calibratedAt time.Time, validDays int, cmin, cmax float64,
	needMin, needMax float64, intervalStart, intervalEnd time.Time) (*domain.Sensor, error) {
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		sn, err := s.Sensors.GetByID(ctx, tx, sensorID)
		if err != nil {
			return err
		}
		if err := sn.Calibrate(calibratedAt, validDays, cmin, cmax, needMin, needMax, intervalStart, intervalEnd); err != nil {
			return err
		}
		sn.CalibratedAt = &calibratedAt
		sn.CalibrationValidDays = validDays
		sn.CalibMinMPa, sn.CalibMaxMPa = cmin, cmax
		sn.Status = domain.SensorActive
		sn.UpdatedAt = s.clk.Now()
		if err := s.Sensors.SaveCalibration(ctx, tx, sn); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "sensor.calibrate",
			Entity: "pressure_sensor", EntityID: sn.Code,
			Detail: "校准覆盖区间 [" + domain.FormatTime(intervalStart) + ", " + domain.FormatTime(intervalEnd) + "]",
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Sensors.GetByID(ctx, s.txm.DB(), sensorID)
}

// CreateCorrosion 腐蚀检测登记（结论按规则阈值自动给出）。
func (s *Service) CreateCorrosion(ctx context.Context, wellboreID, roundID int64, method string,
	lossPct float64, inspectedAt time.Time, reportNo string) (*domain.CorrosionInspection, error) {
	if err := domain.ValidateNewCorrosion(method, reportNo, lossPct); err != nil {
		return nil, err
	}
	if _, err := s.Wellbores.GetByID(ctx, s.txm.DB(), wellboreID); err != nil {
		return nil, err
	}
	// 采用最新已发布规则的壁厚阈值给出结论；无规则时按 40% 默认值。
	maxLoss := 40.0
	if rule, err := s.latestPublishedRule(ctx, s.txm.DB()); err == nil && rule != nil {
		maxLoss = rule.MaxWallLossPct
	}
	c := &domain.CorrosionInspection{
		WellboreID: wellboreID, RoundID: roundID, Method: method, MaxWallLossPct: lossPct,
		Conclusion:  domain.ConcludeCorrosion(lossPct, maxLoss),
		InspectedAt: inspectedAt, ReportNo: reportNo, CreatedAt: s.clk.Now(),
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if err := s.Corrosions.Create(ctx, tx, c); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "corrosion.create",
			Entity: "corrosion_inspection", EntityID: reportNo,
			Detail: "腐蚀检测结论 " + string(c.Conclusion),
		})
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

// ListCorrosions 腐蚀检测分页。
func (s *Service) ListCorrosions(ctx context.Context, wellboreID, cursor, limit int64) ([]domain.CorrosionInspection, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Corrosions.ListByWellbore(ctx, s.txm.DB(), wellboreID, p)
}

// CreateRule 创建完整性规则版本（draft）。
func (s *Service) CreateRule(ctx context.Context, code, name string,
	maxP, minP, maxDev, maxLoss float64, stages, interval int) (*domain.RuleVersion, error) {
	if err := domain.ValidateNewRule(code, name, maxP, minP, maxDev, maxLoss, stages, interval); err != nil {
		return nil, err
	}
	rv := &domain.RuleVersion{
		Code: code, Name: name, Status: domain.RuleDraft,
		MaxPressureMPa: maxP, MinPressureMPa: minP, MaxStageDeviation: maxDev,
		MaxWallLossPct: maxLoss, RequiredStages: stages, ReadingIntervalSec: interval,
		CreatedAt: s.clk.Now(), UpdatedAt: s.clk.Now(),
	}
	if err := s.Rules.Create(ctx, s.txm.DB(), rv); err != nil {
		return nil, err
	}
	return rv, nil
}

// PublishRule 发布规则版本。
func (s *Service) PublishRule(ctx context.Context, id, version int64) (*domain.RuleVersion, error) {
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := s.Rules.GetByID(ctx, tx, id); err != nil {
			return err
		}
		if err := s.Rules.Publish(ctx, tx, id, version, domain.FormatTime(s.clk.Now())); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: s.clk.Now(), Actor: "api", Action: "rule.publish",
			Entity: "rule_version", EntityID: itoa(id), Detail: "规则版本发布",
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Rules.GetByID(ctx, s.txm.DB(), id)
}

// ListRules 规则版本分页。
func (s *Service) ListRules(ctx context.Context, cursor, limit int64) ([]domain.RuleVersion, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Rules.List(ctx, s.txm.DB(), p)
}

// latestPublishedRule 最新发布的规则版本。
func (s *Service) latestPublishedRule(ctx context.Context, q store.Querier) (*domain.RuleVersion, error) {
	rules, _, err := s.Rules.List(ctx, q, domain.PageParams{Cursor: 0, Limit: 200})
	if err != nil {
		return nil, err
	}
	var latest *domain.RuleVersion
	for i := range rules {
		if rules[i].Status != domain.RulePublished {
			continue
		}
		r := rules[i]
		// 取发布时间最新（published_at 最晚）的规则；发布时间相同时按 id 取最大，
		// 以保证连续发布后新记录采用最新发布版本。
		if latest == nil || r.PublishedAt.After(*latest.PublishedAt) ||
			(r.PublishedAt.Equal(*latest.PublishedAt) && r.ID > latest.ID) {
			latest = &r
		}
	}
	return latest, nil
}

func itoa(v int64) string { return strconv.FormatInt(v, 10) }
