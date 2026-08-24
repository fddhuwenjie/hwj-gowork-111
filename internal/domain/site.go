package domain

import "time"

// SiteStatus 储气库状态。
type SiteStatus string

const (
	SiteActive   SiteStatus = "active"
	SiteDisabled SiteStatus = "disabled"
)

// Site 储气库。
type Site struct {
	ID        int64      `json:"id"`
	Code      string     `json:"code"`
	Name      string     `json:"name"`
	Region    string     `json:"region"`
	Status    SiteStatus `json:"status"`
	Version   int64      `json:"version"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

// ValidateNew 校验新建储气库入参。
func ValidateNewSite(code, name string) error {
	if code == "" {
		return InvalidArg("储气库编码不能为空")
	}
	if name == "" {
		return InvalidArg("储气库名称不能为空")
	}
	return nil
}

// GroupStatus 井组状态。
type GroupStatus string

const (
	GroupActive GroupStatus = "active"
	GroupClosed GroupStatus = "closed"
)

// WellGroup 井组。
type WellGroup struct {
	ID        int64       `json:"id"`
	SiteID    int64       `json:"site_id"`
	Code      string      `json:"code"`
	Name      string      `json:"name"`
	Status    GroupStatus `json:"status"`
	Version   int64       `json:"version"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

// ValidateNewGroup 校验井组建档入参。
func ValidateNewGroup(code, name string) error {
	if code == "" {
		return InvalidArg("井组编码不能为空")
	}
	if name == "" {
		return InvalidArg("井组名称不能为空")
	}
	return nil
}
