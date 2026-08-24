package httpx

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"gasstorage/internal/applog"
	"gasstorage/internal/clock"
	"gasstorage/internal/service"
	"gasstorage/internal/store"
)

// newTestServer 基于真实临时 SQLite 文件的测试服务器。
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	path := filepath.Join(t.TempDir(), "api.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("打开测试库失败: %v", err)
	}
	if err := store.Migrate(context.Background(), db); err != nil {
		t.Fatalf("迁移失败: %v", err)
	}
	logger := applog.New(slog.LevelError)
	svc := service.New(store.NewTxManager(db), clock.Real{}, logger)
	srv := NewServer(0, svc, db, logger)
	t.Cleanup(func() { db.Close() })
	return httptest.NewServer(srv.httpServer.Handler)
}

// doJSON 发起 JSON 请求。
func doJSON(t *testing.T, method, url string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	rec := httptest.NewRecorder()
	rec.Code = resp.StatusCode
	var parsed any
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err == nil {
		b, _ := json.Marshal(parsed)
		rec.Body.Write(b)
	}
	for k := range resp.Header {
		rec.Header().Set(k, resp.Header.Get(k))
	}
	return rec
}

// TestHealthz 健康检查。
func TestHealthz(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	rec := doJSON(t, http.MethodGet, ts.URL+"/healthz", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("健康检查应 200，实际 %d", rec.Code)
	}
}

// TestUnifiedError 统一错误格式。
func TestUnifiedError(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	rec := doJSON(t, http.MethodGet, ts.URL+"/api/v1/sites/999", nil, nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("不存在资源应 404，实际 %d", rec.Code)
	}
	var body struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Error.Code != "not_found" {
		t.Fatalf("错误码应为 not_found，实际 %s", body.Error.Code)
	}
	// 非法 JSON → invalid_argument。
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/sites", bytes.NewBufferString("{bad"))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("非法 JSON 应 400，实际 %d", resp.StatusCode)
	}
}

// TestIdempotencyKey 幂等键：重复上报返回首个响应。
func TestIdempotencyKey(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	body := map[string]any{"code": "S-IDEM", "name": "幂等库", "region": ""}
	headers := map[string]string{"Idempotency-Key": "key-001"}
	rec1 := doJSON(t, http.MethodPost, ts.URL+"/api/v1/sites", body, headers)
	if rec1.Code != http.StatusCreated {
		t.Fatalf("首次应 201，实际 %d: %s", rec1.Code, rec1.Body.String())
	}
	rec2 := doJSON(t, http.MethodPost, ts.URL+"/api/v1/sites", body, headers)
	if rec2.Header().Get("Idempotent-Replay") != "true" {
		t.Fatal("重复请求应携带 Idempotent-Replay 头")
	}
	if rec1.Body.String() != rec2.Body.String() {
		t.Fatal("幂等重放必须返回首个响应")
	}
	// 列表只有一条记录（没有重复落库）。
	rec := doJSON(t, http.MethodGet, ts.URL+"/api/v1/sites", nil, nil)
	var page struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatalf("幂等键防重失败，落库 %d 条", len(page.Items))
	}
}

// TestHTTPStablePagination HTTP 层稳定分页。
func TestHTTPStablePagination(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	for i := 0; i < 5; i++ {
		code := "S-P" + string(rune('0'+i))
		rec := doJSON(t, http.MethodPost, ts.URL+"/api/v1/sites",
			map[string]any{"code": code, "name": "库", "region": ""}, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("创建失败: %s", rec.Body.String())
		}
	}
	seen := map[float64]bool{}
	cursor := ""
	for page := 0; page < 10; page++ {
		url := ts.URL + "/api/v1/sites?limit=2"
		if cursor != "" {
			url += "&cursor=" + cursor
		}
		rec := doJSON(t, http.MethodGet, url, nil, nil)
		var body struct {
			Items []struct {
				ID float64 `json:"id"`
			} `json:"items"`
			NextCursor float64 `json:"next_cursor"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		for _, it := range body.Items {
			if seen[it.ID] {
				t.Fatalf("分页重复: %v", it.ID)
			}
			seen[it.ID] = true
		}
		if body.NextCursor == 0 {
			break
		}
		cursor = jsonNumber(body.NextCursor)
	}
	if len(seen) != 5 {
		t.Fatalf("分页应覆盖 5 条，实际 %d", len(seen))
	}
}

func jsonNumber(f float64) string {
	return string(bytes.TrimSuffix([]byte(jsonFloat(f)), []byte(".0")))
}

func jsonFloat(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}
