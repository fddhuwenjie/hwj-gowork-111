package service

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"testing"
	"time"

	"gasstorage/internal/applog"
	"gasstorage/internal/domain"
	"gasstorage/internal/jobs"
)

func annotationJobRunner(e *testEnv) *jobs.Runner {
	return jobs.NewRunner(e.svc.Tx(), e.svc.Clock(), applog.New(slog.LevelError), time.Second)
}

func TestReplacementRetryableFailureRemainsVisible(t *testing.T) {
	e := newTestEnv(t)
	runner := annotationJobRunner(e)
	runner.Register(domain.JobCalibrationExpiry,
		func(context.Context, *sql.Tx) error { return errors.New("临时扫描失败") }, 0)
	e.must(runner.Enqueue(e.ctx, domain.JobCalibrationExpiry, "wellbore=1", 3))
	ran, err := runner.RunOnce(e.ctx)
	e.must(err)
	if !ran {
		t.Fatal("失败处理器应领取到作业")
	}
	records, _, err := e.svc.ListJobs(e.ctx, 0, 20)
	e.must(err)
	if len(records) != 1 || records[0].Status != domain.JobFailed || records[0].Attempts != 1 {
		t.Fatalf("等待重试的失败作业未保留在查询结果中: %+v", records)
	}
}

func TestAnnotationControlReplacementPendingJobVisible(t *testing.T) {
	e := newTestEnv(t)
	runner := annotationJobRunner(e)
	e.must(runner.Enqueue(e.ctx, domain.JobPermitExpiring, "permit=1", 2))
	records, _, err := e.svc.ListJobs(e.ctx, 0, 20)
	e.must(err)
	if len(records) != 1 || records[0].Status != domain.JobPending {
		t.Fatalf("尚未执行的作业应正常显示: %+v", records)
	}
}
