package jobs

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"gasstorage/internal/applog"
	"gasstorage/internal/clock"
	"gasstorage/internal/domain"
	"gasstorage/internal/store"
)

// newJobEnv 作业测试环境。
func newJobEnv(t *testing.T) (*sql.DB, *clock.Fake, *Runner) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jobs.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	clk := clock.NewFake(time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC))
	logger := applog.New(slog.LevelError)
	runner := NewRunner(store.NewTxManager(db), clk, logger, time.Second)
	t.Cleanup(func() { db.Close() })
	return db, clk, runner
}

// TestJobRetryWithBackoff 失败作业按退避重试，成功即止。
func TestJobRetryWithBackoff(t *testing.T) {
	db, clk, runner := newJobEnv(t)
	ctx := context.Background()
	calls := 0
	runner.Register("flaky", func(ctx context.Context, tx *sql.Tx) error {
		calls++
		if calls < 3 {
			return errors.New("模拟失败")
		}
		return nil
	}, 0)
	if err := runner.Enqueue(ctx, "flaky", "", 5); err != nil {
		t.Fatalf("入队失败: %v", err)
	}
	// 第 1 次执行：失败，安排退避 2 秒。
	done, err := runner.RunOnce(ctx)
	if err != nil || !done {
		t.Fatalf("首次执行异常: done=%v err=%v", done, err)
	}
	// 未到退避时间：无作业可执行。
	done, err = runner.RunOnce(ctx)
	if err != nil {
		t.Fatalf("查询失败: %v", err)
	}
	if done {
		t.Fatal("退避时间未到不应重试")
	}
	// 推进时钟越过退避窗口，重试至成功。
	clk.Advance(3 * time.Second)
	done, err = runner.RunOnce(ctx) // 第 2 次失败，退避 4 秒
	if err != nil || !done {
		t.Fatalf("第二次执行异常: done=%v err=%v", done, err)
	}
	clk.Advance(5 * time.Second)
	done, err = runner.RunOnce(ctx) // 第 3 次成功
	if err != nil || !done {
		t.Fatalf("第三次执行异常: done=%v err=%v", done, err)
	}
	if calls != 3 {
		t.Fatalf("应重试 3 次，实际 %d", calls)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM job_record WHERE job_kind='flaky'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "succeeded" {
		t.Fatalf("作业应成功，实际 %s", status)
	}
}

// TestJobRecoveryAfterRestart 重启恢复：running 记录复位并重新执行。
func TestJobRecoveryAfterRestart(t *testing.T) {
	db, clk, _ := newJobEnv(t)
	ctx := context.Background()
	// 模拟进程崩溃：直接把一条记录置为 running。
	if _, err := db.ExecContext(ctx,
		`INSERT INTO job_record(job_kind, status, attempts, max_attempts, run_at, created_at, updated_at)
		 VALUES('crashy','running',1,5,?,?,?)`,
		domain.FormatTime(clk.Now()), domain.FormatTime(clk.Now()), domain.FormatTime(clk.Now())); err != nil {
		t.Fatal(err)
	}
	// 新运行器（模拟重启）执行恢复。
	runner2 := NewRunner(store.NewTxManager(db), clk, applog.New(slog.LevelError), time.Second)
	if err := runner2.Recover(ctx); err != nil {
		t.Fatalf("恢复失败: %v", err)
	}
	executed := false
	runner2.Register("crashy", func(ctx context.Context, tx *sql.Tx) error {
		executed = true
		return nil
	}, 0)
	done, err := runner2.RunOnce(ctx)
	if err != nil || !done {
		t.Fatalf("恢复后应能执行: done=%v err=%v", done, err)
	}
	if !executed {
		t.Fatal("崩溃中断的作业必须被重新执行")
	}
}

// TestScannerCalibrationExpiry 校准到期扫描。
func TestScannerCalibrationExpiry(t *testing.T) {
	db, clk, _ := newJobEnv(t)
	ctx := context.Background()
	// 直接造一个已过校准有效期的在役传感器。
	if _, err := db.ExecContext(ctx,
		`INSERT INTO site(code, name, status, version, created_at, updated_at) VALUES('S','库','active',1,?,?)`,
		domain.FormatTime(clk.Now()), domain.FormatTime(clk.Now())); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO well_group(site_id, code, name, status, version, created_at, updated_at) VALUES(1,'G','组','active',1,?,?)`,
		domain.FormatTime(clk.Now()), domain.FormatTime(clk.Now())); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO wellbore(group_id, code, name, well_type, risk_level, depth_m, status, version, created_at, updated_at)
		 VALUES(1,'W','井','dual','low',1000,'monitoring',1,?,?)`,
		domain.FormatTime(clk.Now()), domain.FormatTime(clk.Now())); err != nil {
		t.Fatal(err)
	}
	calibrated := clk.Now().AddDate(0, 0, -400)
	if _, err := db.ExecContext(ctx,
		`INSERT INTO pressure_sensor(wellbore_id, code, position, range_min_mpa, range_max_mpa, accuracy_pct,
		 calibrated_at, calibration_valid_days, calib_min_mpa, calib_max_mpa, status, version, created_at, updated_at)
		 VALUES(1,'P','wellhead',0,40,0.5,?,30,0,40,'active',1,?,?)`,
		domain.FormatTime(calibrated), domain.FormatTime(clk.Now()), domain.FormatTime(clk.Now())); err != nil {
		t.Fatal(err)
	}
	scanners := NewScanners(clk, 7)
	txm := store.NewTxManager(db)
	if err := txm.WithTx(ctx, func(tx *sql.Tx) error { return scanners.CalibrationExpiry(ctx, tx) }); err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM pressure_sensor WHERE id=1`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "expired" {
		t.Fatalf("传感器应被标记过期，实际 %s", status)
	}
}

// TestScannerRepairTimeout 维修超时扫描并升级异常。
func TestScannerRepairTimeout(t *testing.T) {
	db, clk, _ := newJobEnv(t)
	ctx := context.Background()
	now := domain.FormatTime(clk.Now())
	past := domain.FormatTime(clk.Now().Add(-time.Hour))
	if _, err := db.ExecContext(ctx,
		`INSERT INTO site(code, name, status, version, created_at, updated_at) VALUES('S','库','active',1,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO well_group(site_id, code, name, status, version, created_at, updated_at) VALUES(1,'G','组','active',1,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO wellbore(group_id, code, name, well_type, risk_level, depth_m, status, version, created_at, updated_at)
		 VALUES(1,'W','井','dual','low',1000,'suspended',1,?,?)`, now, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO anomaly(wellbore_id, anomaly_type, severity, status, description, detected_at, version)
		 VALUES(1,'leak','major','repairing','泄漏',?,1)`, now); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx,
		`INSERT INTO repair(anomaly_id, wellbore_id, content, crew, status, started_at, deadline, version)
		 VALUES(1,1,'封堵','一班','in_progress',?,?,1)`, now, past); err != nil {
		t.Fatal(err)
	}
	scanners := NewScanners(clk, 7)
	txm := store.NewTxManager(db)
	if err := txm.WithTx(ctx, func(tx *sql.Tx) error { return scanners.RepairTimeout(ctx, tx) }); err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	var rstatus, aseverity string
	if err := db.QueryRowContext(ctx, `SELECT status FROM repair WHERE id=1`).Scan(&rstatus); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT severity FROM anomaly WHERE id=1`).Scan(&aseverity); err != nil {
		t.Fatal(err)
	}
	if rstatus != "overdue" {
		t.Fatalf("维修应超时，实际 %s", rstatus)
	}
	if aseverity != "critical" {
		t.Fatalf("异常应升级为 critical，实际 %s", aseverity)
	}
}

// TestScannerPermitExpiring 许可临期与过期扫描。
func TestScannerPermitExpiring(t *testing.T) {
	db, clk, _ := newJobEnv(t)
	ctx := context.Background()
	now := clk.Now()
	// 临期许可：3 天后到期。
	insertPermit := func(permitNo string, planID int64, validTo time.Time) {
		t.Helper()
		if _, err := db.ExecContext(ctx,
			`INSERT INTO site(code, name, status, version, created_at, updated_at) VALUES(?,?, 'active',1,?,?)
			 ON CONFLICT(code) DO NOTHING`, "S"+permitNo, "库", domain.FormatTime(now), domain.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO well_group(site_id, code, name, status, version, created_at, updated_at) VALUES(1,?,?, 'active',1,?,?)
			 ON CONFLICT(code) DO NOTHING`, "G"+permitNo, "组", domain.FormatTime(now), domain.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO wellbore(group_id, code, name, well_type, risk_level, depth_m, status, version, created_at, updated_at)
			 VALUES(1,?,?, 'dual','low',1000,'monitoring',1,?,?) ON CONFLICT(code) DO NOTHING`,
			"W"+permitNo, "井", domain.FormatTime(now), domain.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO plan(plan_no, wellbore_id, kind, target_pressure_mpa, planned_start, planned_end, status, version, created_at, updated_at)
			 VALUES(?,1,'injection',20,?,?, 'permitted',1,?,?)`,
			"PL"+permitNo, domain.FormatTime(now), domain.FormatTime(validTo), domain.FormatTime(now), domain.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
		var wbID int64
		if err := db.QueryRowContext(ctx, `SELECT id FROM wellbore WHERE code = ?`, "W"+permitNo).Scan(&wbID); err != nil {
			t.Fatal(err)
		}
		var plID int64
		if err := db.QueryRowContext(ctx, `SELECT id FROM plan WHERE plan_no = ?`, "PL"+permitNo).Scan(&plID); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO permit(permit_no, plan_id, wellbore_id, kind, issued_at, valid_from, valid_to, status, rule_version_id, snapshot_id, reviewer, version, created_at)
			 VALUES(?,?,?,?,?,?,?, 'issued',0,0,'复核',1,?)`,
			permitNo, plID, wbID, "injection", domain.FormatTime(now), domain.FormatTime(now),
			domain.FormatTime(validTo), domain.FormatTime(now)); err != nil {
			t.Fatal(err)
		}
	}
	insertPermit("PM-SOON", 1, now.Add(3*24*time.Hour))
	insertPermit("PM-OUT", 2, now.Add(-time.Hour))
	scanners := NewScanners(clk, 7)
	txm := store.NewTxManager(db)
	if err := txm.WithTx(ctx, func(tx *sql.Tx) error { return scanners.PermitExpiring(ctx, tx) }); err != nil {
		t.Fatalf("扫描失败: %v", err)
	}
	var status string
	if err := db.QueryRowContext(ctx, `SELECT status FROM permit WHERE permit_no='PM-OUT'`).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "expired" {
		t.Fatalf("逾期许可应过期，实际 %s", status)
	}
	var auditCount int
	if err := db.QueryRowContext(ctx,
		`SELECT COUNT(1) FROM audit_log WHERE action='permit.expiring_soon'`).Scan(&auditCount); err != nil {
		t.Fatal(err)
	}
	if auditCount != 1 {
		t.Fatalf("临期许可应记录 1 条审计，实际 %d", auditCount)
	}
}
