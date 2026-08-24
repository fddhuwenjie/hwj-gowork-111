# 地下储气库井筒完整性监测与注采许可服务

单进程 Go HTTP JSON 服务，使用 `database/sql` 与真实嵌入式 SQLite 文件持久化，
覆盖储气库井组建档、井筒结构登记、传感器校准、基线压力采集、注采计划申报、
相邻井影响校核、井口隔离、分阶段压力试验、异常定位、维修复测、完整性复核与许可签发全业务链。

## 快速开始

```bash
# 环境要求：Go toolchain go1.26.5（GOTOOLCHAIN=local）
go build ./...
PORT=8080 DB_PATH=./data/app.db go run ./cmd/server
curl http://localhost:8080/healthz
```

## 配置（环境变量）

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| PORT | 8080 | HTTP 监听端口 |
| DB_PATH | （必填） | SQLite 文件路径，禁止 `:memory:` |
| SHUTDOWN_TIMEOUT_SECONDS | 10 | 优雅关闭超时 |
| JOB_INTERVAL_SECONDS | 5 | 后台作业扫描间隔 |
| JOB_MAX_ATTEMPTS | 5 | 作业最大重试次数 |
| PERMIT_EXPIRING_SOON_DAYS | 7 | 许可临期阈值（天） |

## 文档

- [docs/领域说明.md](docs/领域说明.md)：领域职责、业务主链与关键不变量
- [docs/状态转换表.md](docs/状态转换表.md)：全部实体状态机
- [docs/数据模型.md](docs/数据模型.md)：SQLite 表结构
- [docs/接口契约.md](docs/接口契约.md)：HTTP JSON 接口契约

## 业务主链示例（curl）

```bash
B=http://localhost:8080
# 1. 建档：储气库 → 井组 → 井筒 → 套管层 → 结构登记完成（生成快照）
curl -X POST $B/api/v1/sites -d '{"code":"S1","name":"华储一库","region":"华北"}'
curl -X POST $B/api/v1/sites/1/groups -d '{"code":"G1","name":"一组"}'
curl -X POST $B/api/v1/groups/1/wellbores -d '{"code":"W1","name":"一井","well_type":"dual","risk_level":"medium","depth_m":2500}'
curl -X POST $B/api/v1/wellbores/1/casings -d '{"layer_no":1,"layer_name":"生产套管","outer_diameter_mm":177.8,"wall_thickness_mm":8.05,"top_depth_m":0,"bottom_depth_m":2400,"material":"N80"}'
curl -X POST $B/api/v1/wellbores/1/structure/complete -d '{"version":1}'
# 2. 传感器登记与校准（校准必须覆盖整个检测区间）
curl -X POST $B/api/v1/wellbores/1/sensors -d '{"code":"P1","position":"wellhead","range_min_mpa":0,"range_max_mpa":40,"accuracy_pct":0.5}'
curl -X POST $B/api/v1/sensors/1/calibrate -d '{"version":1,"calibrated_at":"2026-08-01T00:00:00Z","calibration_valid_days":365,"calib_min_mpa":0,"calib_max_mpa":40,"need_min_mpa":5,"need_max_mpa":30,"interval_start":"2026-09-01T00:00:00Z","interval_end":"2026-09-30T00:00:00Z"}'
# 3. 规则版本发布 + 腐蚀检测
curl -X POST $B/api/v1/rule-versions -d '{"code":"RV1","name":"规则v1","max_pressure_mpa":30,"min_pressure_mpa":5,"max_stage_deviation_mpa":2,"max_wall_loss_pct":40,"required_stages":2,"reading_interval_sec":60}'
curl -X POST $B/api/v1/rule-versions/1/publish -d '{"version":1}'
curl -X POST $B/api/v1/wellbores/1/corrosion-inspections -d '{"round_id":0,"method":"ultrasonic","max_wall_loss_pct":10,"inspected_at":"2026-08-10T00:00:00Z","report_no":"RPT-1"}'
# 4. 计划申报（冻结快照/风险/阈值/规则版本）→ 相邻井校核 → 井口隔离
curl -X POST $B/api/v1/wellbores/1/plans -d '{"plan_no":"PL-1","kind":"injection","target_pressure_mpa":25,"planned_start":"2026-09-01T00:00:00Z","planned_end":"2026-09-30T00:00:00Z","rule_version_id":1}'
curl -X POST $B/api/v1/plans/1/neighbor-check -d '{"version":1}'
curl -X POST $B/api/v1/plans/1/isolations -d '{"version":2,"measure_type":"wellhead_valve","applied_by":"张三"}'
# 5. 分阶段压力试验：读数按阶段与时间顺序采集后封存
curl -X POST $B/api/v1/plans/1/tests -d '{"version":3,"stage_no":1,"stage_name":"30%阶梯","target_pressure_mpa":15}'
curl -X POST $B/api/v1/tests/1/readings -H 'Idempotency-Key: batch-1' -d '{"readings":[{"sensor_code":"P1","stage_no":1,"pressure_mpa":14.8,"measured_at":"2026-09-01T01:00:00Z"}]}'
curl -X POST $B/api/v1/tests/1/seal -d '{"version":1}'
# 6. 完整性复核 → 许可签发
curl -X POST $B/api/v1/plans/1/review -d '{"version":5,"reviewer":"李四"}'
curl -X POST $B/api/v1/plans/1/permit -d '{"version":6,"permit_no":"PM-1","reviewer":"李四","valid_from":"2026-09-05T00:00:00Z","valid_to":"2026-12-31T00:00:00Z"}'
```

## 关键规则

- 计划申报即冻结：井筒结构快照、风险等级、压力阈值、规则版本，后续变更不影响在途计划。
- 存在未关闭异常或压力试验缺口时禁止注采；迟到读数只标记 `is_late`，不覆盖已签发许可。
- 维修关闭在同一事务内创建新检测轮次与复测试验，旧轮次取代后证据只读。
- 写接口支持 `Idempotency-Key` 幂等；更新必须携带 `version` 乐观锁；
  列表按主键升序 + `cursor` 稳定分页。
- 后台作业（压力异常扫描、校准到期、维修超时、许可临期、失败重试）
  持久化到 `job_record`，进程重启自动恢复。

## 测试与构建

```bash
go test ./...     # 全部测试使用真实临时 SQLite 文件
go vet ./...

# Docker（linux/amd64 与 linux/arm64 双架构）
./build_docker.sh gasstorage:amd64 linux/amd64
./build_docker.sh gasstorage:arm64 linux/arm64
```

## 部署

单二进制运行，唯一外部依赖是 SQLite 文件所在目录：

```bash
mkdir -p /var/lib/gasstorage
PORT=8080 DB_PATH=/var/lib/gasstorage/app.db ./server
```

服务内置 `/healthz` 健康检查、结构化 JSON 日志、SIGINT/SIGTERM 优雅关闭。
