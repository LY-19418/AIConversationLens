package router_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/ai-conversation-lens/backend/internal/api/handler"
	"github.com/ai-conversation-lens/backend/internal/api/router"
	"github.com/ai-conversation-lens/backend/internal/config"
)

func newEngine() http.Handler {
	gin.SetMode(gin.TestMode)
	cfg := config.Default()
	return router.New(router.Deps{
		Config:       cfg,
		Health:       &handler.Health{Cfg: cfg, MigrateDir: "migrations", Version: "test", Commit: "test"},
		Sync:         &handler.Sync{},
		Conversation: &handler.Conversation{},
		Question:     &handler.Question{},
		Category:     &handler.Category{},
		Job:          &handler.Job{},
		Overview:     &handler.Overview{},
	})
}

func do(t *testing.T, h http.Handler, method, path string, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec, body
}

func TestHealthLive(t *testing.T) {
	rec, body := do(t, newEngine(), http.MethodGet, "/health", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %v", rec.Code, body)
	}
	if body["code"].(float64) != 0 {
		t.Fatalf("code = %v", body["code"])
	}
	if _, ok := body["request_id"]; !ok {
		t.Fatal("缺少 request_id")
	}
}

func TestHealthReadyWithoutDB(t *testing.T) {
	rec, body := do(t, newEngine(), http.MethodGet, "/health/ready", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", rec.Code)
	}
	if body["code"].(float64) != 50003 {
		t.Fatalf("code = %v", body["code"])
	}
}

func TestAuthMatrix(t *testing.T) {
	h := newEngine()

	rec, body := do(t, h, http.MethodGet, "/api/v1/conversations", nil)
	if rec.Code != http.StatusUnauthorized || body["code"].(float64) != 20001 {
		t.Fatalf("no token: status=%d body=%v", rec.Code, body)
	}

	rec, body = do(t, h, http.MethodGet, "/api/v1/conversations", map[string]string{"Authorization": "Bearer wrong"})
	if rec.Code != http.StatusUnauthorized || body["code"].(float64) != 20002 {
		t.Fatalf("wrong token: status=%d body=%v", rec.Code, body)
	}

	rec, body = do(t, h, http.MethodGet, "/api/v1/conversations", map[string]string{"Authorization": "Bearer dev-token"})
	if rec.Code != http.StatusInternalServerError || body["code"].(float64) != 50002 {
		t.Fatalf("valid token / no db: status=%d body=%v", rec.Code, body)
	}
}

// TestThirdBatchRoutesAuthAndNoDB 确认 A-17/A-18/A-19/A-20/A-22/A-23 已注册且受 Bearer 保护；
// 无数据库时统一返回 50002 而不是 404。
func TestThirdBatchRoutesAuthAndNoDB(t *testing.T) {
	h := newEngine()
	routes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/jobs"},
		{http.MethodGet, "/api/v1/jobs/88"},
		{http.MethodPost, "/api/v1/jobs/88/retry"},
		{http.MethodGet, "/api/v1/overview"},
		{http.MethodPost, "/api/v1/questions/12/occurrences/44/detach"},
		{http.MethodPost, "/api/v1/questions/12/occurrences/44/relink"},
	}
	for _, r := range routes {
		rec, body := do(t, h, r.method, r.path, nil)
		if rec.Code != http.StatusUnauthorized || body["code"].(float64) != 20001 {
			t.Fatalf("%s %s 无 token: status=%d body=%v", r.method, r.path, rec.Code, body)
		}
		rec, body = do(t, h, r.method, r.path, map[string]string{"Authorization": "Bearer dev-token"})
		if rec.Code != http.StatusInternalServerError || body["code"].(float64) != 50002 {
			t.Fatalf("%s %s 有效 token 无 DB: status=%d body=%v", r.method, r.path, rec.Code, body)
		}
	}
}

func TestCORSWhitelist(t *testing.T) {
	h := newEngine()

	rec, body := do(t, h, http.MethodGet, "/health", map[string]string{"Origin": "http://evil.example.com"})
	if rec.Code != http.StatusForbidden || body["code"].(float64) != 20003 {
		t.Fatalf("forbidden origin: status=%d body=%v", rec.Code, body)
	}

	rec, _ = do(t, h, http.MethodGet, "/health", map[string]string{"Origin": "http://127.0.0.1:5173"})
	if rec.Code != http.StatusOK {
		t.Fatalf("allowed origin status=%d", rec.Code)
	}
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:5173" {
		t.Fatalf("allow-origin = %q", got)
	}

	rec, _ = do(t, h, http.MethodOptions, "/api/v1/conversations", map[string]string{
		"Origin": "chrome-extension://abcdefghijklmnop",
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("preflight status=%d", rec.Code)
	}
}
