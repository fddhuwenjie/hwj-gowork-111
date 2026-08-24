package domain

import "time"

// CasingLayer 套管层。
type CasingLayer struct {
	ID              int64     `json:"id"`
	WellboreID      int64     `json:"wellbore_id"`
	LayerNo         int       `json:"layer_no"`
	LayerName       string    `json:"layer_name"`
	OuterDiameterMM float64   `json:"outer_diameter_mm"`
	WallThicknessMM float64   `json:"wall_thickness_mm"`
	TopDepthM       float64   `json:"top_depth_m"`
	BottomDepthM    float64   `json:"bottom_depth_m"`
	Material        string    `json:"material"`
	Version         int64     `json:"version"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ValidateNewCasing 校验套管层登记入参。
func ValidateNewCasing(layerNo int, name string, od, wt, top, bottom float64) error {
	if layerNo <= 0 {
		return InvalidArg("套管层序号必须为正整数")
	}
	if name == "" {
		return InvalidArg("套管层名称不能为空")
	}
	if od <= 0 || wt <= 0 {
		return InvalidArg("套管外径与壁厚必须为正数")
	}
	if wt*2 >= od {
		return InvalidArg("套管壁厚不合理：壁厚两倍不得大于等于外径")
	}
	if top < 0 || bottom <= top {
		return InvalidArg("套管顶深/底深区间非法: %.2f ~ %.2f", top, bottom)
	}
	return nil
}

// StructureSnapshot 井筒结构快照载荷。
type StructureSnapshotPayload struct {
	Wellbore Wellbore           `json:"wellbore"`
	Casings  []CasingLayer      `json:"casings"`
	Sensors  []SensorSnapshotIt `json:"sensors"`
}

// SensorSnapshotIt 快照中的传感器条目。
type SensorSnapshotIt struct {
	ID         int64   `json:"id"`
	Code       string  `json:"code"`
	Position   string  `json:"position"`
	RangeMin   float64 `json:"range_min_mpa"`
	RangeMax   float64 `json:"range_max_mpa"`
	Calibrated bool    `json:"calibrated"`
}

// StructureSnapshot 井筒结构快照记录。
type StructureSnapshot struct {
	ID         int64     `json:"id"`
	WellboreID int64     `json:"wellbore_id"`
	RoundID    int64     `json:"round_id,omitempty"`
	Source     string    `json:"source"` // manual / plan_freeze
	Payload    string    `json:"payload"`
	CreatedAt  time.Time `json:"created_at"`
}
