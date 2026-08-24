package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gasstorage/internal/audit"
	"gasstorage/internal/clock"
	"gasstorage/internal/domain"
	"gasstorage/internal/repo"
)

// Scanners 四类周期扫描器：压力异常、校准到期、维修超时、许可临期/过期。
type Scanners struct {
	clk        clock.Clock
	sensors    *repo.SensorRepo
	repairs    *repo.RepairRepo
	anomalies  *repo.AnomalyRepo
	permits    *repo.PermitRepo
	tests      *repo.TestRepo
	readings   *repo.ReadingRepo
	rounds     *repo.RoundRepo
	audit      *audit.Recorder
	permitSoon time.Duration
}

// NewScanners 创建扫描器集合。
func NewScanners(clk clock.Clock, permitExpiringSoonDays int) *Scanners {
	return &Scanners{
		clk:        clk,
		sensors:    repo.NewSensorRepo(),
		repairs:    repo.NewRepairRepo(),
		anomalies:  repo.NewAnomalyRepo(),
		permits:    repo.NewPermitRepo(),
		tests:      repo.NewTestRepo(),
		readings:   repo.NewReadingRepo(),
		rounds:     repo.NewRoundRepo(),
		audit:      audit.NewRecorder(),
		permitSoon: time.Duration(permitExpiringSoonDays) * 24 * time.Hour,
	}
}

// AnomalyScan 压力异常扫描：对迟到进入已封存试验的读数补生成异常。
// 迟到数据只标记与补记异常，绝不修改已签发许可。
func (s *Scanners) AnomalyScan(ctx context.Context, tx *sql.Tx) error {
	now := s.clk.Now()
	// 找出有迟到读数但尚未扫描处理的试验：遍历 is_late 读数并按阈值分类。
	rows, err := tx.QueryContext(ctx,
		`SELECT r.id, r.test_id, r.round_id, r.sensor_id, r.stage_no, r.pressure_mpa, t.target_pressure_mpa, t.plan_id
		 FROM pressure_reading r JOIN pressure_test t ON t.id = r.test_id
		 WHERE r.is_late = 1
 ORDER BY r.id ASC`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type lateItem struct {
		id, testID, roundID, sensorID, stageNo int64
		pressure, target              float64
		planID                        int64
	}
	var items []lateItem
	items = make([]lateItem, 0)
	for rows.Next() {
		var it lateItem
		if err := rows.Scan(&it.id, &it.testID, &it.roundID, &it.sensorID, &it.stageNo, &it.pressure, &it.target, &it.planID); err != nil {
			return err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	count := 0
	for _, it := range items {
		// 阈值：计划冻结 > 宽松默认。
		minP, maxP, maxDev := 0.0, 1e9, 1e9
		if it.planID > 0 {
			var fmin, fmax float64
			var ruleID int64
			if err := tx.QueryRowContext(ctx,
				`SELECT frozen_min_pressure_mpa, frozen_max_pressure_mpa, rule_version_id FROM plan WHERE id = ?`,
				it.planID).Scan(&fmin, &fmax, &ruleID); err == nil {
				minP, maxP = fmin, fmax
				if err := tx.QueryRowContext(ctx,
					`SELECT max_stage_deviation_mpa FROM rule_version WHERE id = ?`, ruleID).Scan(&maxDev); err != nil {
					maxDev = 1e9
				}
			}
		}
		atype, severity, bad := domain.ClassifyPressure(it.pressure, minP, maxP, it.target, maxDev)
		if !bad {
			continue
		}
		// 去重：同试验同传感器同类型异常已存在则跳过。
		var exists int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(1) FROM anomaly WHERE sensor_id = ? AND anomaly_type = ?`,
			it.sensorID, string(atype)).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			continue
		}
		var wellboreID int64
		if err := tx.QueryRowContext(ctx,
			`SELECT wellbore_id FROM detection_round WHERE id = ?`, it.roundID).Scan(&wellboreID); err != nil {
			return err
		}
		a := &domain.Anomaly{
			WellboreID: wellboreID, RoundID: it.roundID, TestID: it.testID, SensorID: it.sensorID,
			AnomalyType: atype, Severity: severity, Status: domain.AnomalyOpen,
			Description: fmt.Sprintf("迟到读数扫描发现越限：试验 %d 传感器 %d 读数 %.3f MPa", it.testID, it.sensorID, it.pressure),
			DetectedAt:  now,
		}
		if err := s.anomalies.Create(ctx, tx, a); err != nil {
			return err
		}
		count++
	}
	if count > 0 {
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "job", Action: "job.anomaly_scan",
			Entity: "job", EntityID: "anomaly_scan",
			Detail: fmt.Sprintf("压力异常扫描补生成异常 %d 个", count),
		})
	}
	return nil
}

// CalibrationExpiry 校准到期扫描。
func (s *Scanners) CalibrationExpiry(ctx context.Context, tx *sql.Tx) error {
	now := s.clk.Now()
	active, err := s.sensors.ListActive(ctx, tx)
	if err != nil {
		return err
	}
	expired := 0
	for _, sn := range active {
		if sn.ExpiredAt(now) {
			if err := s.sensors.MarkExpired(ctx, tx, sn.ID, domain.FormatTime(now)); err != nil {
				return err
			}
			expired++
		}
	}
	if expired > 0 {
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "job", Action: "job.calibration_expiry",
			Entity: "job", EntityID: "calibration_expiry",
			Detail: fmt.Sprintf("校准到期扫描标记 %d 个传感器过期", expired),
		})
	}
	return nil
}

// RepairTimeout 维修超时扫描：超时维修置 overdue 并升级关联异常严重度。
func (s *Scanners) RepairTimeout(ctx context.Context, tx *sql.Tx) error {
	now := s.clk.Now()
	candidates, err := s.repairs.ListTimeoutCandidates(ctx, tx, domain.FormatTime(now))
	if err != nil {
		return err
	}
	count := 0
	for _, rp := range candidates {
		if err := s.repairs.MarkOverdue(ctx, tx, rp.ID); err != nil {
			return err
		}
		if err := s.anomalies.Escalate(ctx, tx, rp.AnomalyID, domain.SeverityCritical); err != nil {
			return err
		}
		count++
	}
	if count > 0 {
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "job", Action: "job.repair_timeout",
			Entity: "job", EntityID: "repair_timeout",
			Detail: fmt.Sprintf("维修超时扫描处理 %d 个维修", count),
		})
	}
	return nil
}

// PermitExpiring 许可临期/过期扫描：过期置 expired，临期记录审计事件。
func (s *Scanners) PermitExpiring(ctx context.Context, tx *sql.Tx) error {
	now := s.clk.Now()
	issued, err := s.permits.ListIssued(ctx, tx)
	if err != nil {
		return err
	}
	expired, expiring := 0, 0
	for _, p := range issued {
		if now.After(p.ValidTo) {
			if err := s.permits.MarkExpired(ctx, tx, p.ID); err != nil {
				return err
			}
			expired++
			continue
		}
		if p.ExpiringSoon(now, s.permitSoon) {
			expiring++
			if err := s.audit.Record(ctx, tx, audit.Entry{
				At: now, Actor: "job", Action: "permit.expiring_soon",
				Entity: "permit", EntityID: p.PermitNo,
				Detail: fmt.Sprintf("许可 %s 将于 %s 到期", p.PermitNo, domain.FormatTime(p.ValidTo)),
			}); err != nil {
				return err
			}
		}
	}
	if expired > 0 {
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "job", Action: "job.permit_expiring",
			Entity: "job", EntityID: "permit_expiring",
			Detail: fmt.Sprintf("许可扫描：过期 %d，临期 %d", expired, expiring),
		})
	}
	return nil
}
