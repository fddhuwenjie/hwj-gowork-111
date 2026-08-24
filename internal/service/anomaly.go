package service

import (
	"context"
	"database/sql"
	"fmt"

	"gasstorage/internal/audit"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// LocateAnomaly 异常定位登记。
func (s *Service) LocateAnomaly(ctx context.Context, anomalyID, version int64, description string) (*domain.Anomaly, error) {
	if description == "" {
		return nil, domain.InvalidArg("定位描述不能为空")
	}
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := s.Anomalies.GetByID(ctx, tx, anomalyID)
		if err != nil {
			return err
		}
		if err := a.Transit(domain.AnomalyLocated); err != nil {
			return err
		}
		now := s.clk.Now()
		if err := s.Anomalies.TransitStatus(ctx, tx, anomalyID, version,
			domain.AnomalyLocated, "located_at", domain.FormatTime(now)); err != nil {
			return err
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "anomaly.locate",
			Entity: "anomaly", EntityID: itoa(anomalyID), Detail: description,
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Anomalies.GetByID(ctx, s.txm.DB(), anomalyID)
}

// CloseAnomaly 复测通过后关闭异常：要求关联复测试验已 passed。
func (s *Service) CloseAnomaly(ctx context.Context, anomalyID, version int64) (*domain.Anomaly, error) {
	err := s.txm.WithTx(ctx, func(tx *sql.Tx) error {
		a, err := s.Anomalies.GetByID(ctx, tx, anomalyID)
		if err != nil {
			return err
		}
		if err := a.Transit(domain.AnomalyClosed); err != nil {
			return err
		}
		// 必须存在已通过的复测试验（维修关闭时创建）。
		repairs, _, err := s.Repairs.List(ctx, tx, a.WellboreID, domain.PageParams{Cursor: 0, Limit: 200})
		if err != nil {
			return err
		}
		retestOK := false
		for _, rp := range repairs {
			if rp.AnomalyID != anomalyID || rp.RetestTestID == 0 {
				continue
			}
			t, err := s.Tests.GetByID(ctx, tx, rp.RetestTestID)
			if err != nil {
				return err
			}
			if t.Status == domain.TestPassed {
				retestOK = true
				break
			}
		}
		if !retestOK {
			return domain.Precondition("异常 %d 没有通过的复测试验，禁止关闭", anomalyID)
		}
		now := s.clk.Now()
		if err := s.Anomalies.TransitStatus(ctx, tx, anomalyID, version,
			domain.AnomalyClosed, "closed_at", domain.FormatTime(now)); err != nil {
			return err
		}
		// 井筒从暂停恢复监测。
		w, err := s.Wellbores.GetByID(ctx, tx, a.WellboreID)
		if err != nil {
			return err
		}
		if w.Status == domain.WellSuspended {
			open, err := s.Anomalies.ListOpenByWellbore(ctx, tx, a.WellboreID)
			if err != nil {
				return err
			}
			remaining := 0
			for _, oa := range open {
				if oa.ID != anomalyID {
					remaining++
				}
			}
			if remaining == 0 {
				if err := s.Wellbores.UpdateStatus(ctx, tx, w.ID, w.Version,
					domain.WellMonitoring, domain.FormatTime(now)); err != nil {
					return err
				}
			}
		}
		return s.audit.Record(ctx, tx, audit.Entry{
			At: now, Actor: "api", Action: "anomaly.close",
			Entity: "anomaly", EntityID: itoa(anomalyID), Detail: "复测通过，异常关闭",
		})
	})
	if err != nil {
		return nil, err
	}
	return s.Anomalies.GetByID(ctx, s.txm.DB(), anomalyID)
}

// GetAnomaly 查询异常。
func (s *Service) GetAnomaly(ctx context.Context, id int64) (*domain.Anomaly, error) {
	return s.Anomalies.GetByID(ctx, s.txm.DB(), id)
}

// ListAnomalies 异常分页。
func (s *Service) ListAnomalies(ctx context.Context, wellboreID int64, status string, cursor, limit int64) ([]domain.Anomaly, int64, error) {
	p := domain.NormalizePage(cursor, int(limit))
	return s.Anomalies.List(ctx, s.txm.DB(), wellboreID, status, p)
}

// suspendWellboreIfCritical 严重异常时暂停井筒（封存事务内调用）。
func (s *Service) suspendWellboreIfCritical(ctx context.Context, q store.Querier, wellboreID int64) error {
	open, err := s.Anomalies.ListOpenByWellbore(ctx, q, wellboreID)
	if err != nil {
		return err
	}
	critical := false
	for _, a := range open {
		if a.Severity == domain.SeverityCritical {
			critical = true
			break
		}
	}
	if !critical {
		return nil
	}
	w, err := s.Wellbores.GetByID(ctx, q, wellboreID)
	if err != nil {
		return err
	}
	if w.Status == domain.WellMonitoring || w.Status == domain.WellIsolated {
		if err := s.Wellbores.UpdateStatus(ctx, q, w.ID, w.Version,
			domain.WellSuspended, domain.FormatTime(s.clk.Now())); err != nil {
			return err
		}
		return s.audit.Record(ctx, q, audit.Entry{
			At: s.clk.Now(), Actor: "system", Action: "wellbore.suspend",
			Entity: "wellbore", EntityID: w.Code,
			Detail: fmt.Sprintf("存在 critical 异常，井筒 %d 暂停注采", wellboreID),
		})
	}
	return nil
}
