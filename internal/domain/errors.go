// Package domain 定义领域模型、状态机与业务规则。
package domain

import "fmt"

// ErrorCode 统一错误码。
type ErrorCode string

const (
	CodeInvalidArgument    ErrorCode = "invalid_argument"
	CodeNotFound           ErrorCode = "not_found"
	CodeStateConflict      ErrorCode = "state_conflict"
	CodeVersionConflict    ErrorCode = "version_conflict"
	CodePreconditionFailed ErrorCode = "precondition_failed"
	CodeInternal           ErrorCode = "internal"
)

// Error 领域错误，携带错误码。
type Error struct {
	Code    ErrorCode
	Message string
}

func (e *Error) Error() string { return e.Message }

// NewError 创建领域错误。
func NewError(code ErrorCode, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// InvalidArg 参数错误。
func InvalidArg(format string, args ...any) *Error {
	return NewError(CodeInvalidArgument, format, args...)
}

// NotFound 资源不存在。
func NotFound(format string, args ...any) *Error {
	return NewError(CodeNotFound, format, args...)
}

// StateConflict 状态机非法迁移。
func StateConflict(format string, args ...any) *Error {
	return NewError(CodeStateConflict, format, args...)
}

// VersionConflict 乐观锁冲突。
func VersionConflict(format string, args ...any) *Error {
	return NewError(CodeVersionConflict, format, args...)
}

// Precondition 前置条件不满足。
func Precondition(format string, args ...any) *Error {
	return NewError(CodePreconditionFailed, format, args...)
}

// CodeOf 从任意错误提取错误码（非领域错误视为 internal）。
func CodeOf(err error) ErrorCode {
	if e, ok := err.(*Error); ok {
		return e.Code
	}
	return CodeInternal
}
