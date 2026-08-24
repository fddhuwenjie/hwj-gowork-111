package store

import (
	"context"
	"database/sql"
	"fmt"
)

// schemaDDL 全量建表语句，幂等执行（IF NOT EXISTS）。
const schemaDDL = `
CREATE TABLE IF NOT EXISTS site (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  region TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS well_group (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  site_id INTEGER NOT NULL REFERENCES site(id),
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  status TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS wellbore (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  group_id INTEGER NOT NULL REFERENCES well_group(id),
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  well_type TEXT NOT NULL,
  risk_level TEXT NOT NULL,
  depth_m REAL NOT NULL,
  status TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS casing_layer (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  layer_no INTEGER NOT NULL,
  layer_name TEXT NOT NULL,
  outer_diameter_mm REAL NOT NULL,
  wall_thickness_mm REAL NOT NULL,
  top_depth_m REAL NOT NULL,
  bottom_depth_m REAL NOT NULL,
  material TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE(wellbore_id, layer_no)
);
CREATE TABLE IF NOT EXISTS pressure_sensor (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  code TEXT NOT NULL UNIQUE,
  position TEXT NOT NULL,
  range_min_mpa REAL NOT NULL,
  range_max_mpa REAL NOT NULL,
  accuracy_pct REAL NOT NULL,
  calibrated_at TEXT,
  calibration_valid_days INTEGER NOT NULL DEFAULT 0,
  calib_min_mpa REAL NOT NULL DEFAULT 0,
  calib_max_mpa REAL NOT NULL DEFAULT 0,
  status TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS corrosion_inspection (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  round_id INTEGER NOT NULL DEFAULT 0,
  method TEXT NOT NULL,
  max_wall_loss_pct REAL NOT NULL,
  conclusion TEXT NOT NULL,
  inspected_at TEXT NOT NULL,
  report_no TEXT NOT NULL UNIQUE,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS rule_version (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  code TEXT NOT NULL UNIQUE,
  name TEXT NOT NULL,
  status TEXT NOT NULL,
  max_pressure_mpa REAL NOT NULL,
  min_pressure_mpa REAL NOT NULL,
  max_stage_deviation_mpa REAL NOT NULL,
  max_wall_loss_pct REAL NOT NULL,
  required_stages INTEGER NOT NULL,
  reading_interval_sec INTEGER NOT NULL,
  published_at TEXT,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS detection_round (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  round_no INTEGER NOT NULL,
  reason TEXT NOT NULL,
  status TEXT NOT NULL,
  opened_at TEXT NOT NULL,
  sealed_at TEXT,
  version INTEGER NOT NULL DEFAULT 1,
  UNIQUE(wellbore_id, round_no)
);
CREATE TABLE IF NOT EXISTS plan (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  plan_no TEXT NOT NULL UNIQUE,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  kind TEXT NOT NULL,
  target_pressure_mpa REAL NOT NULL,
  planned_start TEXT NOT NULL,
  planned_end TEXT NOT NULL,
  status TEXT NOT NULL,
  rule_version_id INTEGER NOT NULL DEFAULT 0,
  frozen_risk_level TEXT NOT NULL DEFAULT '',
  frozen_min_pressure_mpa REAL NOT NULL DEFAULT 0,
  frozen_max_pressure_mpa REAL NOT NULL DEFAULT 0,
  frozen_snapshot_id INTEGER NOT NULL DEFAULT 0,
  frozen_at TEXT,
  neighbor_check_result TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS isolation (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  plan_id INTEGER NOT NULL REFERENCES plan(id),
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  measure_type TEXT NOT NULL,
  applied_by TEXT NOT NULL,
  applied_at TEXT NOT NULL,
  status TEXT NOT NULL,
  released_at TEXT,
  released_by TEXT NOT NULL DEFAULT '',
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS pressure_test (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  round_id INTEGER NOT NULL REFERENCES detection_round(id),
  plan_id INTEGER NOT NULL DEFAULT 0,
  stage_no INTEGER NOT NULL,
  stage_name TEXT NOT NULL,
  target_pressure_mpa REAL NOT NULL,
  status TEXT NOT NULL,
  started_at TEXT NOT NULL,
  sealed_at TEXT,
  version INTEGER NOT NULL DEFAULT 1,
  UNIQUE(round_id, stage_no)
);
CREATE TABLE IF NOT EXISTS pressure_reading (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  test_id INTEGER NOT NULL REFERENCES pressure_test(id),
  round_id INTEGER NOT NULL,
  sensor_id INTEGER NOT NULL REFERENCES pressure_sensor(id),
  stage_no INTEGER NOT NULL,
  pressure_mpa REAL NOT NULL,
  measured_at TEXT NOT NULL,
  seq INTEGER NOT NULL,
  received_at TEXT NOT NULL,
  is_late INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  UNIQUE(test_id, sensor_id, stage_no, measured_at)
);
CREATE TABLE IF NOT EXISTS anomaly (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  round_id INTEGER NOT NULL DEFAULT 0,
  test_id INTEGER NOT NULL DEFAULT 0,
  sensor_id INTEGER NOT NULL DEFAULT 0,
  anomaly_type TEXT NOT NULL,
  severity TEXT NOT NULL,
  status TEXT NOT NULL,
  description TEXT NOT NULL,
  detected_at TEXT NOT NULL,
  located_at TEXT,
  closed_at TEXT,
  version INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS repair (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  anomaly_id INTEGER NOT NULL REFERENCES anomaly(id),
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  content TEXT NOT NULL,
  crew TEXT NOT NULL,
  status TEXT NOT NULL,
  started_at TEXT NOT NULL,
  deadline TEXT NOT NULL,
  finished_at TEXT,
  closed_at TEXT,
  retest_round_id INTEGER NOT NULL DEFAULT 0,
  retest_test_id INTEGER NOT NULL DEFAULT 0,
  version INTEGER NOT NULL DEFAULT 1
);
CREATE TABLE IF NOT EXISTS permit (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  permit_no TEXT NOT NULL UNIQUE,
  plan_id INTEGER NOT NULL UNIQUE REFERENCES plan(id),
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  kind TEXT NOT NULL,
  issued_at TEXT NOT NULL,
  valid_from TEXT NOT NULL,
  valid_to TEXT NOT NULL,
  status TEXT NOT NULL,
  rule_version_id INTEGER NOT NULL,
  snapshot_id INTEGER NOT NULL,
  reviewer TEXT NOT NULL,
  version INTEGER NOT NULL DEFAULT 1,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS structure_snapshot (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  wellbore_id INTEGER NOT NULL REFERENCES wellbore(id),
  round_id INTEGER NOT NULL DEFAULT 0,
  source TEXT NOT NULL,
  payload TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS idempotency_key (
  key TEXT PRIMARY KEY,
  method TEXT NOT NULL,
  path TEXT NOT NULL,
  status_code INTEGER NOT NULL,
  response_body TEXT NOT NULL,
  created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS audit_log (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  at TEXT NOT NULL,
  actor TEXT NOT NULL,
  action TEXT NOT NULL,
  entity TEXT NOT NULL,
  entity_id TEXT NOT NULL,
  detail TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS job_record (
  id INTEGER PRIMARY KEY AUTOINCREMENT,
  job_kind TEXT NOT NULL,
  payload TEXT NOT NULL DEFAULT '',
  status TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0,
  max_attempts INTEGER NOT NULL DEFAULT 5,
  run_at TEXT NOT NULL,
  last_error TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_reading_test ON pressure_reading(test_id, stage_no, seq);
CREATE INDEX IF NOT EXISTS idx_anomaly_wellbore ON anomaly(wellbore_id, status);
CREATE INDEX IF NOT EXISTS idx_plan_wellbore ON plan(wellbore_id, status);
CREATE INDEX IF NOT EXISTS idx_job_status ON job_record(status, run_at);
`

// Migrate 执行 schema 迁移（幂等）。
func Migrate(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, schemaDDL); err != nil {
		return fmt.Errorf("schema 迁移失败: %w", err)
	}
	return nil
}
