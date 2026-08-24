package domain

import "time"

// AnomalyType 异常类型。
type AnomalyType string

const (
	AnomalyOverpressure  AnomalyType = "overpressure"  // 超压
	AnomalyUnderpressure AnomalyType = "underpressure" // 欠压
	AnomalyDeviation     AnomalyType = "deviation"     // 阶段偏差
	AnomalyLeak          AnomalyType = "leak"          // 疑似泄漏
)

// AnomalySeverity 异常严重度。
type AnomalySeverity string

const (
	SeverityMinor    AnomalySeverity = "minor"
	SeverityMajor    AnomalySeverity = "major"
	SeverityCritical AnomalySeverity = "critical"
)

// AnomalyStatus 异常状态。
type AnomalyStatus string

const (
	AnomalyOpen      AnomalyStatus = "open"
	AnomalyLocating  AnomalyStatus = "locating"
	AnomalyLocated   AnomalyStatus = "located"
	AnomalyRepairing AnomalyStatus = "repairing"
	AnomalyRetesting AnomalyStatus = "retesting"
	AnomalyClosed    AnomalyStatus = "closed"
)

// Anomaly 异常事件。
type Anomaly struct {
	ID          int64           `json:"id"`
	WellboreID  int64           `json:"wellbore_id"`
	RoundID     int64           `json:"round_id"`
	TestID      int64           `json:"test_id,omitempty"`
	SensorID    int64           `json:"sensor_id,omitempty"`
	AnomalyType AnomalyType     `json:"anomaly_type"`
	Severity    AnomalySeverity `json:"severity"`
	Status      AnomalyStatus   `json:"status"`
	Description string          `json:"description"`
	DetectedAt  time.Time       `json:"detected_at"`
	LocatedAt   *time.Time      `json:"located_at,omitempty"`
	ClosedAt    *time.Time      `json:"closed_at,omitempty"`
	Version     int64           `json:"version"`
}

// anomalyTransitions 异常状态机。
var anomalyTransitions = map[AnomalyStatus][]AnomalyStatus{
	AnomalyOpen:      {AnomalyLocating, AnomalyLocated},
	AnomalyLocating:  {AnomalyLocated},
	AnomalyLocated:   {AnomalyRepairing},
	AnomalyRepairing: {AnomalyRetesting},
	AnomalyRetesting: {AnomalyClosed},
}

// Transit 校验异常状态迁移。
func (a *Anomaly) Transit(to AnomalyStatus) error {
	for _, s := range anomalyTransitions[a.Status] {
		if s == to {
			return nil
		}
	}
	return StateConflict("异常 %d 不允许从 %s 迁移到 %s", a.ID, a.Status, to)
}

// IsClosed 是否已关闭。
func (a *Anomaly) IsClosed() bool { return a.Status == AnomalyClosed }

// ClassifyPressure 依据冻结阈值对读数进行分类；返回 nil 表示正常。
func ClassifyPressure(pressure, minP, maxP, target, maxDeviation float64) (AnomalyType, AnomalySeverity, bool) {
	switch {
	case pressure > maxP:
		if pressure > maxP*1.1 {
			return AnomalyOverpressure, SeverityCritical, true
		}
		return AnomalyOverpressure, SeverityMajor, true
	case pressure < minP:
		return AnomalyUnderpressure, SeverityMajor, true
	}
	dev := pressure - target
	if dev < 0 {
		dev = -dev
	}
	if dev > maxDeviation {
		return AnomalyDeviation, SeverityMinor, true
	}
	return "", "", false
}

// RepairStatus 维修状态。
type RepairStatus string

const (
	RepairInProgress RepairStatus = "in_progress"
	RepairDone       RepairStatus = "done"
	RepairClosed     RepairStatus = "closed"
	RepairOverdue    RepairStatus = "overdue"
)

// Repair 维修作业。
type Repair struct {
	ID            int64        `json:"id"`
	AnomalyID     int64        `json:"anomaly_id"`
	WellboreID    int64        `json:"wellbore_id"`
	Content       string       `json:"content"`
	Crew          string       `json:"crew"`
	Status        RepairStatus `json:"status"`
	StartedAt     time.Time    `json:"started_at"`
	Deadline      time.Time    `json:"deadline"`
	FinishedAt    *time.Time   `json:"finished_at,omitempty"`
	ClosedAt      *time.Time   `json:"closed_at,omitempty"`
	RetestRoundID int64        `json:"retest_round_id,omitempty"`
	RetestTestID  int64        `json:"retest_test_id,omitempty"`
	Version       int64        `json:"version"`
}

// ValidateNewRepair 校验维修创建入参。
func ValidateNewRepair(content, crew string, deadline time.Time, now time.Time) error {
	if content == "" {
		return InvalidArg("维修内容不能为空")
	}
	if crew == "" {
		return InvalidArg("维修班组不能为空")
	}
	if !deadline.After(now) {
		return InvalidArg("维修时限必须晚于当前时间")
	}
	return nil
}

// IsTimeout 维修是否超时。
func (r *Repair) IsTimeout(now time.Time) bool {
	return (r.Status == RepairInProgress || r.Status == RepairDone) && now.After(r.Deadline)
}
