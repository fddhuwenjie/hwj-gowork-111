package domain

import "time"

// WellType 井筒用途类型。
type WellType string

const (
	WellInjection  WellType = "injection"  // 注气井
	WellWithdrawal WellType = "withdrawal" // 采气井
	WellDual       WellType = "dual"       // 注采两用井
)

// Valid 校验井型合法性。
func (t WellType) Valid() bool {
	switch t {
	case WellInjection, WellWithdrawal, WellDual:
		return true
	}
	return false
}

// RiskLevel 井筒风险等级。
type RiskLevel string

const (
	RiskLow    RiskLevel = "low"
	RiskMedium RiskLevel = "medium"
	RiskHigh   RiskLevel = "high"
)

// Valid 校验风险等级合法性。
func (r RiskLevel) Valid() bool {
	switch r {
	case RiskLow, RiskMedium, RiskHigh:
		return true
	}
	return false
}

// WellboreStatus 井筒状态。
type WellboreStatus string

const (
	WellRegistering WellboreStatus = "registering" // 结构登记中
	WellReady       WellboreStatus = "ready"       // 就绪
	WellMonitoring  WellboreStatus = "monitoring"  // 监测中
	WellIsolated    WellboreStatus = "isolated"    // 已隔离
	WellSuspended   WellboreStatus = "suspended"   // 暂停注采
)

// Wellbore 井筒。
type Wellbore struct {
	ID        int64          `json:"id"`
	GroupID   int64          `json:"group_id"`
	Code      string         `json:"code"`
	Name      string         `json:"name"`
	WellType  WellType       `json:"well_type"`
	RiskLevel RiskLevel      `json:"risk_level"`
	DepthM    float64        `json:"depth_m"`
	Status    WellboreStatus `json:"status"`
	Version   int64          `json:"version"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
}

// ValidateNewWellbore 校验井筒登记入参。
func ValidateNewWellbore(code, name string, wt WellType, rl RiskLevel, depth float64) error {
	if code == "" {
		return InvalidArg("井筒编码不能为空")
	}
	if name == "" {
		return InvalidArg("井筒名称不能为空")
	}
	if !wt.Valid() {
		return InvalidArg("非法井型: %s", wt)
	}
	if !rl.Valid() {
		return InvalidArg("非法风险等级: %s", rl)
	}
	if depth <= 0 {
		return InvalidArg("井深必须为正数")
	}
	return nil
}

// CanApplyKind 判断该井型是否允许申报 kind 类计划。
func (w *Wellbore) CanApplyKind(kind PlanKind) bool {
	if w.WellType == WellDual {
		return true
	}
	if kind == PlanInjection {
		return w.WellType == WellInjection
	}
	return w.WellType == WellWithdrawal
}

// Transit 井筒状态迁移校验。
func (w *Wellbore) Transit(to WellboreStatus) error {
	allowed := map[WellboreStatus][]WellboreStatus{
		WellRegistering: {WellReady},
		WellReady:       {WellMonitoring},
		WellMonitoring:  {WellIsolated, WellSuspended},
		WellIsolated:    {WellMonitoring, WellSuspended},
		WellSuspended:   {WellMonitoring},
	}
	for _, s := range allowed[w.Status] {
		if s == to {
			return nil
		}
	}
	return StateConflict("井筒 %d 不允许从 %s 迁移到 %s", w.ID, w.Status, to)
}
