package domain

import "time"

// RoundReason 检测轮次原因。
type RoundReason string

const (
	RoundBaseline   RoundReason = "baseline"    // 基线压力采集
	RoundScheduled  RoundReason = "scheduled"   // 例行检测
	RoundPrePermit  RoundReason = "pre_permit"  // 许可前检测
	RoundPostRepair RoundReason = "post_repair" // 维修复测
)

// RoundStatus 检测轮次状态。
type RoundStatus string

const (
	RoundOpen       RoundStatus = "open"
	RoundSealed     RoundStatus = "sealed"
	RoundSuperseded RoundStatus = "superseded"
)

// DetectionRound 检测轮次。
type DetectionRound struct {
	ID         int64       `json:"id"`
	WellboreID int64       `json:"wellbore_id"`
	RoundNo    int         `json:"round_no"`
	Reason     RoundReason `json:"reason"`
	Status     RoundStatus `json:"status"`
	OpenedAt   time.Time   `json:"opened_at"`
	SealedAt   *time.Time  `json:"sealed_at,omitempty"`
	Version    int64       `json:"version"`
}

// ValidReason 校验轮次原因。
func ValidReason(r RoundReason) bool {
	switch r {
	case RoundBaseline, RoundScheduled, RoundPrePermit, RoundPostRepair:
		return true
	}
	return false
}

// Writable 轮次证据是否可写（superseded 后只读）。
func (r *DetectionRound) Writable() bool { return r.Status == RoundOpen }

// TestStatus 压力试验状态。
type TestStatus string

const (
	TestCollecting TestStatus = "collecting"
	TestPassed     TestStatus = "passed"
	TestFailed     TestStatus = "failed"
	TestGap        TestStatus = "gap"
)

// PressureTest 压力试验（分阶段）。
type PressureTest struct {
	ID             int64      `json:"id"`
	RoundID        int64      `json:"round_id"`
	PlanID         int64      `json:"plan_id,omitempty"`
	StageNo        int        `json:"stage_no"`
	StageName      string     `json:"stage_name"`
	TargetPressure float64    `json:"target_pressure_mpa"`
	Status         TestStatus `json:"status"`
	StartedAt      time.Time  `json:"started_at"`
	SealedAt       *time.Time `json:"sealed_at,omitempty"`
	Version        int64      `json:"version"`
}

// PressureReading 压力读数。
type PressureReading struct {
	ID          int64     `json:"id"`
	TestID      int64     `json:"test_id"`
	RoundID     int64     `json:"round_id"`
	SensorID    int64     `json:"sensor_id"`
	StageNo     int       `json:"stage_no"`
	PressureMPa float64   `json:"pressure_mpa"`
	MeasuredAt  time.Time `json:"measured_at"`
	Seq         int64     `json:"seq"`
	ReceivedAt  time.Time `json:"received_at"`
	IsLate      bool      `json:"is_late"`
	CreatedAt   time.Time `json:"created_at"`
}

// ReadingInput 批量上报读数条目。
type ReadingInput struct {
	SensorCode  string    `json:"sensor_code"`
	StageNo     int       `json:"stage_no"`
	PressureMPa float64   `json:"pressure_mpa"`
	MeasuredAt  time.Time `json:"measured_at"`
}

// Validate 校验单条读数。
func (r ReadingInput) Validate() error {
	if r.SensorCode == "" {
		return InvalidArg("读数缺少传感器编码")
	}
	if r.StageNo <= 0 {
		return InvalidArg("读数阶段号必须为正整数")
	}
	if r.PressureMPa < 0 {
		return InvalidArg("压力读数不得为负")
	}
	if r.MeasuredAt.IsZero() {
		return InvalidArg("读数缺少采集时间")
	}
	return nil
}

// CheckStageCompleteness 校验单个试验阶段：每个在役传感器在该阶段
// 至少有一条读数，且读数按采集时间递增。返回缺口描述（空 = 完整）。
func CheckStageCompleteness(sensorIDs []int64, stageNo int, readings []PressureReading) []string {
	bySensor := map[int64][]PressureReading{}
	for _, r := range readings {
		if r.StageNo == stageNo {
			bySensor[r.SensorID] = append(bySensor[r.SensorID], r)
		}
	}
	var gaps []string
	for _, sid := range sensorIDs {
		list := bySensor[sid]
		if len(list) == 0 {
			gaps = append(gaps, NewError(CodePreconditionFailed,
				"传感器 %d 缺少阶段 %d 的读数", sid, stageNo).Message)
			continue
		}
		for i := 1; i < len(list); i++ {
			if list[i].MeasuredAt.Before(list[i-1].MeasuredAt) {
				gaps = append(gaps, NewError(CodePreconditionFailed,
					"传感器 %d 阶段 %d 读数时间乱序", sid, stageNo).Message)
				break
			}
		}
	}
	return gaps
}

// CheckReadingCompleteness 校验“每个在役传感器 × 每个阶段”读数无缺口，
// 且同一阶段内读数按时间顺序递增。返回缺口描述列表（空 = 完整）。
func CheckReadingCompleteness(sensorIDs []int64, requiredStages int, readings []PressureReading) []string {
	bySensorStage := map[int64]map[int][]PressureReading{}
	for _, r := range readings {
		m, ok := bySensorStage[r.SensorID]
		if !ok {
			m = map[int][]PressureReading{}
			bySensorStage[r.SensorID] = m
		}
		m[r.StageNo] = append(m[r.StageNo], r)
	}
	var gaps []string
	for _, sid := range sensorIDs {
		stageMap := bySensorStage[sid]
		prevStageEnd := time.Time{}
		for stage := 1; stage <= requiredStages; stage++ {
			list := stageMap[stage]
			if len(list) == 0 {
				gaps = append(gaps, NewError(CodePreconditionFailed,
					"传感器 %d 缺少阶段 %d 的读数", sid, stage).Message)
				continue
			}
			// 阶段内时间顺序与跨阶段顺序校验。
			for i := 1; i < len(list); i++ {
				if list[i].MeasuredAt.Before(list[i-1].MeasuredAt) {
					gaps = append(gaps, NewError(CodePreconditionFailed,
						"传感器 %d 阶段 %d 读数时间乱序", sid, stage).Message)
					break
				}
			}
			if !prevStageEnd.IsZero() && list[0].MeasuredAt.Before(prevStageEnd) {
				gaps = append(gaps, NewError(CodePreconditionFailed,
					"传感器 %d 阶段 %d 读数早于上一阶段结束时间", sid, stage).Message)
			}
			prevStageEnd = list[len(list)-1].MeasuredAt
		}
	}
	return gaps
}
