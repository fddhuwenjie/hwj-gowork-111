// Package config 负责从环境变量加载服务配置。
package config

import (
	"fmt"
	"os"
	"strconv"
	"time"
)

// Config 服务运行配置。
type Config struct {
	// Port HTTP 监听端口。
	Port int
	// DBPath SQLite 文件路径（必须为真实文件，禁止 :memory:）。
	DBPath string
	// ShutdownTimeout 优雅关闭最长等待时间。
	ShutdownTimeout time.Duration
	// JobInterval 后台作业扫描间隔。
	JobInterval time.Duration
	// JobMaxAttempts 后台作业最大重试次数。
	JobMaxAttempts int
	// PermitExpiringSoonDays 许可临期阈值（天）。
	PermitExpiringSoonDays int
}

const (
	defaultPort            = 8080
	defaultShutdownSeconds = 10
	defaultJobIntervalSec  = 5
	defaultJobMaxAttempts  = 5
	defaultPermitSoonDays  = 7
)

// Load 从环境变量读取配置：PORT、DB_PATH 为必需语义，
// 其余项带默认值。
func Load() (Config, error) {
	cfg := Config{
		Port:                   defaultPort,
		ShutdownTimeout:        defaultShutdownSeconds * time.Second,
		JobInterval:            defaultJobIntervalSec * time.Second,
		JobMaxAttempts:         defaultJobMaxAttempts,
		PermitExpiringSoonDays: defaultPermitSoonDays,
	}
	if v := os.Getenv("PORT"); v != "" {
		p, err := strconv.Atoi(v)
		if err != nil || p <= 0 || p > 65535 {
			return Config{}, fmt.Errorf("无效的 PORT: %q", v)
		}
		cfg.Port = p
	}
	cfg.DBPath = os.Getenv("DB_PATH")
	if cfg.DBPath == "" {
		return Config{}, fmt.Errorf("缺少必需的 DB_PATH 环境变量")
	}
	if cfg.DBPath == ":memory:" {
		return Config{}, fmt.Errorf("DB_PATH 不允许使用 :memory:，必须持久化到真实文件")
	}
	if v := os.Getenv("SHUTDOWN_TIMEOUT_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("无效的 SHUTDOWN_TIMEOUT_SECONDS: %q", v)
		}
		cfg.ShutdownTimeout = time.Duration(n) * time.Second
	}
	if v := os.Getenv("JOB_INTERVAL_SECONDS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("无效的 JOB_INTERVAL_SECONDS: %q", v)
		}
		cfg.JobInterval = time.Duration(n) * time.Second
	}
	if v := os.Getenv("JOB_MAX_ATTEMPTS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("无效的 JOB_MAX_ATTEMPTS: %q", v)
		}
		cfg.JobMaxAttempts = n
	}
	if v := os.Getenv("PERMIT_EXPIRING_SOON_DAYS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			return Config{}, fmt.Errorf("无效的 PERMIT_EXPIRING_SOON_DAYS: %q", v)
		}
		cfg.PermitExpiringSoonDays = n
	}
	return cfg, nil
}
