package domain

import "time"

// CorrosionConclusion 腐蚀检测结论。
type CorrosionConclusion string

const (
	CorrosionPass  CorrosionConclusion = "pass"
	CorrosionWatch CorrosionConclusion = "watch"
	CorrosionFail  CorrosionConclusion = "fail"
)

// CorrosionInspection 腐蚀检测记录。
type CorrosionInspection struct {
	ID             int64               `json:"id"`
	WellboreID     int64               `json:"wellbore_id"`
	RoundID        int64               `json:"round_id"`
	Method         string              `json:"method"`
	MaxWallLossPct float64             `json:"max_wall_loss_pct"`
	Conclusion     CorrosionConclusion `json:"conclusion"`
	InspectedAt    time.Time           `json:"inspected_at"`
	ReportNo       string              `json:"report_no"`
	Version        int64               `json:"version"`
	CreatedAt      time.Time           `json:"created_at"`
}

// ValidateNewCorrosion 校验腐蚀检测登记入参。
func ValidateNewCorrosion(method, reportNo string, lossPct float64) error {
	switch method {
	case "magnetic", "ultrasonic", "eddy_current":
	default:
		return InvalidArg("非法腐蚀检测方法: %s", method)
	}
	if reportNo == "" {
		return InvalidArg("检测报告编号不能为空")
	}
	if lossPct < 0 || lossPct > 100 {
		return InvalidArg("最大壁厚损失百分比非法: %.2f", lossPct)
	}
	return nil
}

// Conclude 根据规则阈值给出检测结论。
func ConcludeCorrosion(lossPct, maxAllowedPct float64) CorrosionConclusion {
	switch {
	case lossPct >= maxAllowedPct:
		return CorrosionFail
	case lossPct >= maxAllowedPct*0.7:
		return CorrosionWatch
	default:
		return CorrosionPass
	}
}

// RuleStatus 规则版本状态。
type RuleStatus string

const (
	RuleDraft     RuleStatus = "draft"
	RulePublished RuleStatus = "published"
	RuleRetired   RuleStatus = "retired"
)

// RuleVersion 完整性规则版本。
type RuleVersion struct {
	ID                 int64      `json:"id"`
	Code               string     `json:"code"`
	Name               string     `json:"name"`
	Status             RuleStatus `json:"status"`
	MaxPressureMPa     float64    `json:"max_pressure_mpa"`
	MinPressureMPa     float64    `json:"min_pressure_mpa"`
	MaxStageDeviation  float64    `json:"max_stage_deviation_mpa"`
	MaxWallLossPct     float64    `json:"max_wall_loss_pct"`
	RequiredStages     int        `json:"required_stages"`
	ReadingIntervalSec int        `json:"reading_interval_sec"`
	PublishedAt        *time.Time `json:"published_at,omitempty"`
	Version            int64      `json:"version"`
	CreatedAt          time.Time  `json:"created_at"`
	UpdatedAt          time.Time  `json:"updated_at"`
}

// ValidateNewRule 校验规则版本入参。
func ValidateNewRule(code, name string, maxP, minP, maxDev, maxLoss float64, stages, interval int) error {
	if code == "" || name == "" {
		return InvalidArg("规则编码与名称不能为空")
	}
	if maxP <= minP {
		return InvalidArg("压力上下限非法: %.3f ~ %.3f", minP, maxP)
	}
	if maxDev <= 0 {
		return InvalidArg("阶段偏差阈值必须为正数")
	}
	if maxLoss <= 0 || maxLoss > 100 {
		return InvalidArg("壁厚损失阈值非法: %.2f", maxLoss)
	}
	if stages <= 0 || stages > 10 {
		return InvalidArg("阶段数必须在 1~10 之间")
	}
	if interval <= 0 {
		return InvalidArg("读数间隔必须为正整数秒")
	}
	return nil
}
