// Package jobs 提供可重启恢复的后台作业运行器与扫描任务。
package jobs

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"time"

	"gasstorage/internal/applog"
	"gasstorage/internal/clock"
	"gasstorage/internal/domain"
	"gasstorage/internal/repo"
	"gasstorage/internal/store"
)

// Handler 作业处理器。
type Handler func(ctx context.Context, tx *sql.Tx) error

// Runner 后台作业运行器：持久化作业记录，失败退避重试，重启恢复。
type Runner struct {
	txm        *store.TxManager
	clk        clock.Clock
	log        *applog.Logger
	jobRepo    *repo.JobRepo
	handlers   map[domain.JobKind]Handler
	reschedule map[domain.JobKind]time.Duration
	interval   time.Duration

	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// NewRunner 创建运行器。
func NewRunner(txm *store.TxManager, clk clock.Clock, logger *applog.Logger, interval time.Duration) *Runner {
	return &Runner{
		txm:        txm,
		clk:        clk,
		log:        logger,
		jobRepo:    repo.NewJobRepo(),
		handlers:   map[domain.JobKind]Handler{},
		reschedule: map[domain.JobKind]time.Duration{},
		interval:   interval,
	}
}

// Register 注册作业处理器；periodic > 0 时成功后自动按该周期重调度。
func (r *Runner) Register(kind domain.JobKind, h Handler, periodic time.Duration) {
	r.handlers[kind] = h
	if periodic > 0 {
		r.reschedule[kind] = periodic
	}
}

// Recover 重启恢复：中断的 running 记录复位为 pending。
func (r *Runner) Recover(ctx context.Context) error {
	n, err := r.jobRepo.ResetStaleRunning(ctx, r.txm.DB(), domain.FormatTime(r.clk.Now()))
	if err != nil {
		return err
	}
	if n > 0 {
		r.log.InfoContext(ctx, "后台作业重启恢复", "reset_running", n)
	}
	return nil
}

// Enqueue 登记一次性作业（立即到期）。
func (r *Runner) Enqueue(ctx context.Context, kind domain.JobKind, payload string, maxAttempts int) error {
	now := r.clk.Now()
	j := &domain.JobRecord{
		JobKind: kind, Payload: payload, Status: domain.JobPending,
		MaxAttempts: maxAttempts, RunAt: now, CreatedAt: now, UpdatedAt: now,
	}
	return r.jobRepo.Enqueue(ctx, r.txm.DB(), j)
}

// EnqueueScanners 为扫描器登记周期作业（同类未完成作业已存在时跳过，重启安全）。
func (r *Runner) EnqueueScanners(ctx context.Context, kinds []domain.JobKind, maxAttempts int) error {
	for _, kind := range kinds {
		exists, err := r.jobRepo.ExistsPending(ctx, r.txm.DB(), string(kind))
		if err != nil {
			return err
		}
		if exists {
			continue
		}
		if err := r.Enqueue(ctx, kind, "", maxAttempts); err != nil {
			return err
		}
	}
	return nil
}

// RunOnce 执行一轮：抢占一个到期作业并执行。返回是否执行了作业。
func (r *Runner) RunOnce(ctx context.Context) (bool, error) {
	now := domain.FormatTime(r.clk.Now())
	job, err := r.jobRepo.Claim(ctx, r.txm.DB(), now)
	if err != nil {
		return false, err
	}
	if job == nil {
		return false, nil
	}
	h, ok := r.handlers[job.JobKind]
	if !ok {
		err := errors.New("未注册的作业类型: " + string(job.JobKind))
		return true, r.fail(ctx, job, err)
	}
	execErr := r.txm.WithTx(ctx, func(tx *sql.Tx) error { return h(ctx, tx) })
	if execErr != nil {
		r.log.ErrorContext(ctx, "后台作业执行失败", "job_id", job.ID, "kind", job.JobKind, "error", execErr)
		return true, r.fail(ctx, job, execErr)
	}
	if err := r.jobRepo.Succeed(ctx, r.txm.DB(), job.ID, domain.FormatTime(r.clk.Now())); err != nil {
		return true, err
	}
	// 周期作业成功后自动重调度。
	if period, ok := r.reschedule[job.JobKind]; ok {
		now := r.clk.Now()
		next := &domain.JobRecord{
			JobKind: job.JobKind, Payload: job.Payload, Status: domain.JobPending,
			MaxAttempts: job.MaxAttempts, RunAt: now.Add(period), CreatedAt: now, UpdatedAt: now,
		}
		if err := r.jobRepo.Enqueue(ctx, r.txm.DB(), next); err != nil {
			return true, err
		}
	}
	r.log.InfoContext(ctx, "后台作业执行成功", "job_id", job.ID, "kind", job.JobKind, "attempts", job.Attempts)
	return true, nil
}

// fail 标记失败并按指数退避安排下次重试。
func (r *Runner) fail(ctx context.Context, job *domain.JobRecord, execErr error) error {
	next := r.clk.Now().Add(job.RetryDelay())
	return r.jobRepo.Fail(ctx, r.txm.DB(), job, execErr.Error(),
		domain.FormatTime(next), domain.FormatTime(r.clk.Now()))
}

// Start 启动周期循环（后台 goroutine）。
func (r *Runner) Start(ctx context.Context) {
	r.mu.Lock()
	if r.cancel != nil {
		r.mu.Unlock()
		return
	}
	cctx, cancel := context.WithCancel(ctx)
	r.cancel = cancel
	r.mu.Unlock()
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		ticker := time.NewTicker(r.interval)
		defer ticker.Stop()
		for {
			select {
			case <-cctx.Done():
				return
			case <-ticker.C:
				for {
					done, err := r.RunOnce(cctx)
					if err != nil && !errors.Is(err, context.Canceled) {
						r.log.ErrorContext(cctx, "后台作业循环错误", "error", err)
					}
					if !done {
						break
					}
				}
			}
		}
	}()
}

// Stop 停止循环并等待退出。
func (r *Runner) Stop() {
	r.mu.Lock()
	cancel := r.cancel
	r.cancel = nil
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	r.wg.Wait()
}
