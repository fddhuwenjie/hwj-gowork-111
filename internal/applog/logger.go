// Package applog 提供结构化 JSON 日志。
package applog

import (
	"context"
	"log/slog"
	"os"
)

// Logger 结构化日志器。
type Logger struct {
	*slog.Logger
}

// New 创建输出到 stdout 的 JSON 日志器。
func New(level slog.Level) *Logger {
	h := slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: level})
	return &Logger{slog.New(h)}
}

// With 附加公共字段。
func (l *Logger) With(args ...any) *Logger {
	return &Logger{l.Logger.With(args...)}
}

// InfoContext 记录 info 级日志。
func (l *Logger) InfoContext(ctx context.Context, msg string, args ...any) {
	l.Logger.InfoContext(ctx, msg, args...)
}

// ErrorContext 记录 error 级日志。
func (l *Logger) ErrorContext(ctx context.Context, msg string, args ...any) {
	l.Logger.ErrorContext(ctx, msg, args...)
}
