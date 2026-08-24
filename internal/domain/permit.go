package domain

import "time"

// PermitStatus 许可状态。
type PermitStatus string

const (
	PermitIssued  PermitStatus = "issued"
	PermitExpired PermitStatus = "expired"
	PermitRevoked PermitStatus = "revoked"
)

// Permit 注采许可。
type Permit struct {
	ID            int64        `json:"id"`
	PermitNo      string       `json:"permit_no"`
	PlanID        int64        `json:"plan_id"`
	WellboreID    int64        `json:"wellbore_id"`
	Kind          PlanKind     `json:"kind"`
	IssuedAt      time.Time    `json:"issued_at"`
	ValidFrom     time.Time    `json:"valid_from"`
	ValidTo       time.Time    `json:"valid_to"`
	Status        PermitStatus `json:"status"`
	RuleVersionID int64        `json:"rule_version_id"`
	SnapshotID    int64        `json:"snapshot_id"`
	Reviewer      string       `json:"reviewer"`
	Version       int64        `json:"version"`
	CreatedAt     time.Time    `json:"created_at"`
}

// ValidateIssue 校验许可签发入参。
func ValidateIssue(reviewer string, validFrom, validTo time.Time) error {
	if reviewer == "" {
		return InvalidArg("复核人不能为空")
	}
	if !validTo.After(validFrom) {
		return InvalidArg("许可有效期区间非法")
	}
	return nil
}

// ExpiringSoon 许可是否在 horizon 内临期。
func (p *Permit) ExpiringSoon(now time.Time, horizon time.Duration) bool {
	if p.Status != PermitIssued {
		return false
	}
	return !p.ValidTo.Before(now) && p.ValidTo.Before(now.Add(horizon))
}

// JobStatus 后台作业状态。
type JobStatus string

const (
	JobPending   JobStatus = "pending"
	JobRunning   JobStatus = "running"
	JobSucceeded JobStatus = "succeeded"
	JobFailed    JobStatus = "failed"
)

// JobKind 后台作业类型。
type JobKind string

const (
	JobAnomalyScan       JobKind = "anomaly_scan"       // 压力异常扫描
	JobCalibrationExpiry JobKind = "calibration_expiry" // 校准到期扫描
	JobRepairTimeout     JobKind = "repair_timeout"     // 维修超时扫描
	JobPermitExpiring    JobKind = "permit_expiring"    // 许可临期扫描
)

// JobRecord 后台作业持久化记录（支持重试与重启恢复）。
type JobRecord struct {
	ID          int64     `json:"id"`
	JobKind     JobKind   `json:"job_kind"`
	Payload     string    `json:"payload"`
	Status      JobStatus `json:"status"`
	Attempts    int       `json:"attempts"`
	MaxAttempts int       `json:"max_attempts"`
	RunAt       time.Time `json:"run_at"`
	LastError   string    `json:"last_error,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// RetryDelay 指数退避（秒）。
func (j *JobRecord) RetryDelay() time.Duration {
	d := time.Duration(1<<uint(j.Attempts)) * time.Second
	if d > 5*time.Minute {
		d = 5 * time.Minute
	}
	return d
}
