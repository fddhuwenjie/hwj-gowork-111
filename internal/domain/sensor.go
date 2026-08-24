package domain

import "time"

// SensorStatus 传感器状态。
type SensorStatus string

const (
	SensorPending  SensorStatus = "pending"  // 待校准
	SensorActive   SensorStatus = "active"   // 在役
	SensorExpired  SensorStatus = "expired"  // 校准过期
	SensorDisabled SensorStatus = "disabled" // 停用
)

// Sensor 压力传感器。
type Sensor struct {
	ID                   int64        `json:"id"`
	WellboreID           int64        `json:"wellbore_id"`
	Code                 string       `json:"code"`
	Position             string       `json:"position"` // wellhead/tubing/annulus
	RangeMinMPa          float64      `json:"range_min_mpa"`
	RangeMaxMPa          float64      `json:"range_max_mpa"`
	AccuracyPct          float64      `json:"accuracy_pct"`
	CalibratedAt         *time.Time   `json:"calibrated_at,omitempty"`
	CalibrationValidDays int          `json:"calibration_valid_days"`
	CalibMinMPa          float64      `json:"calib_min_mpa"`
	CalibMaxMPa          float64      `json:"calib_max_mpa"`
	Status               SensorStatus `json:"status"`
	Version              int64        `json:"version"`
	CreatedAt            time.Time    `json:"created_at"`
	UpdatedAt            time.Time    `json:"updated_at"`
}

// ValidateNewSensor 校验传感器登记入参。
func ValidateNewSensor(code, position string, rmin, rmax, acc float64) error {
	if code == "" {
		return InvalidArg("传感器编码不能为空")
	}
	switch position {
	case "wellhead", "tubing", "annulus":
	default:
		return InvalidArg("非法传感器安装位置: %s", position)
	}
	if rmax <= rmin {
		return InvalidArg("传感器量程非法: %.3f ~ %.3f", rmin, rmax)
	}
	if acc <= 0 || acc > 5 {
		return InvalidArg("传感器精度百分比非法: %.3f", acc)
	}
	return nil
}

// Calibrate 校准规则：校准量程必须覆盖检测压力区间 [needMin, needMax]，
// 校准有效期必须覆盖检测时间区间 [intervalStart, intervalEnd]。
func (s *Sensor) Calibrate(at time.Time, validDays int, cmin, cmax float64,
	needMin, needMax float64, intervalStart, intervalEnd time.Time) error {
	if s.Status == SensorDisabled {
		return StateConflict("传感器 %d 已停用，禁止校准", s.ID)
	}
	if validDays <= 0 {
		return InvalidArg("校准有效天数必须为正整数")
	}
	if cmax <= cmin {
		return InvalidArg("校准量程非法: %.3f ~ %.3f", cmin, cmax)
	}
	// 校准量程必须覆盖整个检测压力区间。
	if cmin > needMin || cmax < needMax {
		return Precondition("校准量程 [%.3f, %.3f] 未覆盖检测区间 [%.3f, %.3f]",
			cmin, cmax, needMin, needMax)
	}
	// 校准有效期必须覆盖整个检测时间区间。
	validTo := at.AddDate(0, 0, validDays)
	if at.After(intervalStart) || validTo.Before(intervalEnd) {
		return Precondition("校准有效期 [%s, %s] 未覆盖检测时间区间 [%s, %s]",
			FormatTime(at), FormatTime(validTo), FormatTime(intervalStart), FormatTime(intervalEnd))
	}
	return nil
}

// CalibrationCovers 判断当前校准是否覆盖指定压力区间与完整时间窗。
// 与 Calibrate 的规则一致：校准量程必须覆盖 [needMin, needMax]，
// 校准有效期 [CalibratedAt, validTo] 必须覆盖整个检测时间窗 [start, end]（端点含）。
// 用于前置条件复核：即便传感器状态仍为 active（后台到期扫描尚未标记 expired），
// 只要有效期未覆盖计划窗口即判定为未覆盖，从而阻断复核与许可签发。
func (s *Sensor) CalibrationCovers(needMin, needMax float64, start, end time.Time) bool {
	if s.Status != SensorActive || s.CalibratedAt == nil {
		return false
	}
	// 校准量程必须覆盖整个检测压力区间。
	if s.CalibMinMPa > needMin || s.CalibMaxMPa < needMax {
		return false
	}
	// 校准有效期必须覆盖整个检测时间区间：起点不晚于 start，终点不早于 end。
	validTo := s.CalibratedAt.AddDate(0, 0, s.CalibrationValidDays)
	if s.CalibratedAt.After(start) || validTo.Before(end) {
		return false
	}
	return true
}

// ExpiredAt 校准是否已在 now 过期。
func (s *Sensor) ExpiredAt(now time.Time) bool {
	if s.Status != SensorActive || s.CalibratedAt == nil {
		return false
	}
	return now.After(s.CalibratedAt.AddDate(0, 0, s.CalibrationValidDays))
}
