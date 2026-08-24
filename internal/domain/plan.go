package domain

import "time"

// PlanKind 计划类型。
type PlanKind string

const (
	PlanInjection  PlanKind = "injection"  // 注气
	PlanWithdrawal PlanKind = "withdrawal" // 采气
)

// Valid 校验计划类型。
func (k PlanKind) Valid() bool { return k == PlanInjection || k == PlanWithdrawal }

// PlanStatus 计划状态。
type PlanStatus string

const (
	PlanDraft           PlanStatus = "draft"
	PlanSubmitted       PlanStatus = "submitted"
	PlanNeighborChecked PlanStatus = "neighbor_checked"
	PlanIsolated        PlanStatus = "isolated"
	PlanTesting         PlanStatus = "testing"
	PlanTested          PlanStatus = "tested"
	PlanReviewing       PlanStatus = "reviewing"
	PlanPermitted       PlanStatus = "permitted"
	PlanRejected        PlanStatus = "rejected"
	PlanCancelled       PlanStatus = "cancelled"
)

// Plan 注气/采气计划。
type Plan struct {
	ID                  int64      `json:"id"`
	PlanNo              string     `json:"plan_no"`
	WellboreID          int64      `json:"wellbore_id"`
	Kind                PlanKind   `json:"kind"`
	TargetPressureMPa   float64    `json:"target_pressure_mpa"`
	PlannedStart        time.Time  `json:"planned_start"`
	PlannedEnd          time.Time  `json:"planned_end"`
	Status              PlanStatus `json:"status"`
	RuleVersionID       int64      `json:"rule_version_id"`
	FrozenRiskLevel     string     `json:"frozen_risk_level"`
	FrozenMinPressure   float64    `json:"frozen_min_pressure_mpa"`
	FrozenMaxPressure   float64    `json:"frozen_max_pressure_mpa"`
	FrozenSnapshotID    int64      `json:"frozen_snapshot_id"`
	FrozenAt            *time.Time `json:"frozen_at,omitempty"`
	NeighborCheckResult string     `json:"neighbor_check_result"`
	Version             int64      `json:"version"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`
}

// ValidateNewPlan 校验计划申报入参。
func ValidateNewPlan(planNo string, kind PlanKind, target float64, start, end time.Time) error {
	if planNo == "" {
		return InvalidArg("计划编号不能为空")
	}
	if !kind.Valid() {
		return InvalidArg("非法计划类型: %s", kind)
	}
	if target <= 0 {
		return InvalidArg("目标压力必须为正数")
	}
	if !end.After(start) {
		return InvalidArg("计划结束时间必须晚于开始时间")
	}
	return nil
}

// planTransitions 计划状态机。
var planTransitions = map[PlanStatus][]PlanStatus{
	PlanDraft:           {PlanSubmitted, PlanCancelled},
	PlanSubmitted:       {PlanNeighborChecked, PlanRejected, PlanCancelled},
	PlanNeighborChecked: {PlanIsolated, PlanCancelled},
	PlanIsolated:        {PlanTesting, PlanCancelled},
	PlanTesting:         {PlanTested, PlanRejected},
	PlanTested:          {PlanReviewing, PlanRejected},
	PlanReviewing:       {PlanPermitted, PlanRejected},
	PlanRejected:        {PlanNeighborChecked, PlanIsolated},
}

// Transit 校验计划状态迁移。
func (p *Plan) Transit(to PlanStatus) error {
	for _, s := range planTransitions[p.Status] {
		if s == to {
			return nil
		}
	}
	return StateConflict("计划 %d 不允许从 %s 迁移到 %s", p.ID, p.Status, to)
}

// Frozen 是否已冻结。
func (p *Plan) Frozen() bool { return p.FrozenAt != nil }

// IsolationStatus 隔离措施状态。
type IsolationStatus string

const (
	IsolationActive   IsolationStatus = "active"
	IsolationReleased IsolationStatus = "released"
)

// Isolation 井口隔离措施。
type Isolation struct {
	ID          int64           `json:"id"`
	PlanID      int64           `json:"plan_id"`
	WellboreID  int64           `json:"wellbore_id"`
	MeasureType string          `json:"measure_type"`
	AppliedBy   string          `json:"applied_by"`
	AppliedAt   time.Time       `json:"applied_at"`
	Status      IsolationStatus `json:"status"`
	ReleasedAt  *time.Time      `json:"released_at,omitempty"`
	ReleasedBy  string          `json:"released_by,omitempty"`
	Version     int64           `json:"version"`
	CreatedAt   time.Time       `json:"created_at"`
}

// ValidateMeasureType 校验隔离措施类型。
func ValidateMeasureType(t string) error {
	switch t {
	case "wellhead_valve", "downhole_plug", "surface_choke":
		return nil
	}
	return InvalidArg("非法隔离措施类型: %s", t)
}
