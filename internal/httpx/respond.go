package httpx

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"gasstorage/internal/domain"
)

// errorBody 统一错误响应体。
type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

var errNotFoundRoute = domain.NotFound("路由不存在")

// statusOf 错误码 → HTTP 状态。
func statusOf(code domain.ErrorCode) int {
	switch code {
	case domain.CodeInvalidArgument:
		return http.StatusBadRequest
	case domain.CodeNotFound:
		return http.StatusNotFound
	case domain.CodeStateConflict, domain.CodeVersionConflict:
		return http.StatusConflict
	case domain.CodePreconditionFailed:
		return http.StatusPreconditionFailed
	default:
		return http.StatusInternalServerError
	}
}

// writeError 输出统一错误。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	code := domain.CodeOf(err)
	msg := err.Error()
	var de *domain.Error
	if !errors.As(err, &de) {
		msg = "内部错误"
		logInternalError(r, err)
	}
	writeJSON(w, statusOf(code), errorBody{Error: errorDetail{Code: string(code), Message: msg}})
}

// internalErrorLogger 内部错误日志钩子（由 server 注入）。
var internalErrorLogger func(r *http.Request, err error)

// SetInternalErrorLogger 设置内部错误日志钩子。
func SetInternalErrorLogger(fn func(r *http.Request, err error)) { internalErrorLogger = fn }

func logInternalError(r *http.Request, err error) {
	if internalErrorLogger != nil {
		internalErrorLogger(r, err)
	}
}

// writeJSON 输出 JSON。
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// decodeJSON 解析请求体。
func decodeJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return domain.InvalidArg("请求体 JSON 非法: %v", err)
	}
	return nil
}

// pathID 解析路径中的 int64 参数。
func pathID(r *http.Request, name string) (int64, error) {
	raw := Params(r.Context())[name]
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, domain.InvalidArg("路径参数 %s 非法: %q", name, raw)
	}
	return id, nil
}

// pageParams 解析分页查询参数。
func pageParams(r *http.Request) (cursor, limit int64, err error) {
	q := r.URL.Query()
	if v := q.Get("cursor"); v != "" {
		cursor, err = strconv.ParseInt(v, 10, 64)
		if err != nil || cursor < 0 {
			return 0, 0, domain.InvalidArg("cursor 非法: %q", v)
		}
	}
	if v := q.Get("limit"); v != "" {
		limit, err = strconv.ParseInt(v, 10, 64)
		if err != nil || limit <= 0 {
			return 0, 0, domain.InvalidArg("limit 非法: %q", v)
		}
	}
	return cursor, limit, nil
}

// pageResponse 分页响应。
func pageResponse[T any](items []T, next int64) map[string]any {
	if items == nil {
		items = []T{}
	}
	return map[string]any{"items": items, "next_cursor": next}
}
