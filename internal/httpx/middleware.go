package httpx

import (
	"bytes"
	"database/sql"
	"net/http"
	"time"

	"gasstorage/internal/applog"
	"gasstorage/internal/domain"
	"gasstorage/internal/repo"
)

// captureWriter 捕获响应状态与正文（幂等存储用）。
type captureWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (w *captureWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

func (w *captureWriter) Write(b []byte) (int, error) {
	w.buf.Write(b)
	return w.ResponseWriter.Write(b)
}

// loggingMiddleware 结构化访问日志。
func loggingMiddleware(log *applog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		cw := &captureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(cw, r)
		log.InfoContext(r.Context(), "http_access",
			"method", r.Method, "path", r.URL.Path, "status", cw.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

// recoveryMiddleware panic 恢复。
func recoveryMiddleware(log *applog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				log.ErrorContext(r.Context(), "http_panic", "panic", rec, "path", r.URL.Path)
				writeError(w, r, domain.NewError(domain.CodeInternal, "内部错误"))
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// idempotencyMiddleware 幂等键处理：重复写请求返回首个响应。
func idempotencyMiddleware(idem *repo.IdemRepo, db *sql.DB, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			next.ServeHTTP(w, r)
			return
		}
		key := r.Header.Get("Idempotency-Key")
		if key == "" {
			next.ServeHTTP(w, r)
			return
		}
		rec, err := idem.Get(r.Context(), db, key, r.Method, r.URL.Path)
		if err != nil {
			writeError(w, r, err)
			return
		}
		if rec != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Idempotent-Replay", "true")
			w.WriteHeader(rec.StatusCode)
			_, _ = w.Write([]byte(rec.ResponseBody))
			return
		}
		cw := &captureWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(cw, r)
		// 仅成功响应（2xx）参与幂等存储，错误允许重试。
		if cw.status >= 200 && cw.status < 300 {
			_ = idem.Save(r.Context(), db, key, r.Method, r.URL.Path,
				cw.status, cw.buf.String(), time.Now().UTC().Format(time.RFC3339Nano))
		}
	})
}
