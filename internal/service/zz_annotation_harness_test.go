package service

import (
	"strings"
	"testing"

	"gasstorage/internal/domain"
)

func TestReplacementMinorAnomalyBlocksPrecondition(t *testing.T) {
	e := newTestEnv(t)
	wb, sensorID, _ := e.scaffold()
	a := &domain.Anomaly{WellboreID: wb, SensorID: sensorID, AnomalyType: domain.AnomalyLeak, Severity: domain.SeverityMinor, Status: domain.AnomalyOpen, Description: "轻微泄漏", DetectedAt: baseTime}
	e.must(e.svc.Anomalies.Create(e.ctx, e.db, a))
	gaps, err := e.svc.PreconditionGaps(e.ctx, wb)
	e.must(err)
	found := false
	for _, gap := range gaps { if strings.Contains(gap, "未关闭异常") && strings.Contains(gap, "minor") { found = true; break } }
	if !found { t.Fatalf("未关闭 minor 异常未出现在前置条件缺口中: %v", gaps) }
}

func TestAnnotationControlReplacementCriticalAnomalyBlocksPrecondition(t *testing.T) {
	e := newTestEnv(t)
	wb, sensorID, _ := e.scaffold()
	a := &domain.Anomaly{WellboreID: wb, SensorID: sensorID, AnomalyType: domain.AnomalyOverpressure, Severity: domain.SeverityCritical, Status: domain.AnomalyOpen, Description: "严重超压", DetectedAt: baseTime}
	e.must(e.svc.Anomalies.Create(e.ctx, e.db, a))
	gaps, err := e.svc.PreconditionGaps(e.ctx, wb)
	e.must(err)
	for _, gap := range gaps { if strings.Contains(gap, "未关闭异常") && strings.Contains(gap, "critical") { return } }
	t.Fatalf("critical 异常应阻断前置条件: %v", gaps)
}
