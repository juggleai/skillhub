package httpserver

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/juggle/skillhub/server/internal/platform/config"
	"github.com/juggle/skillhub/server/internal/governance"
	"github.com/juggle/skillhub/server/internal/skill"
)

func newTestHandler() http.Handler {
	return NewHandler(config.Config{
		RequestTimeout: 5 * time.Second,
	}, slog.New(slog.NewTextHandler(io.Discard, nil)), Services{})
}

func TestHealthEnvelope(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/health", nil)
	request.Header.Set("Accept-Language", "en-US")
	recorder := httptest.NewRecorder()

	newTestHandler().ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	var response Envelope
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if response.Code != 0 || response.RequestID == "" || response.Message != "Service is healthy" {
		t.Fatalf("unexpected response: %#v", response)
	}
}

func TestAuthProvidersSetCSRFCookie(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/auth/providers", nil)
	recorder := httptest.NewRecorder()

	newTestHandler().ServeHTTP(recorder, request)

	response := recorder.Result()
	defer response.Body.Close()
	cookies := response.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "XSRF-TOKEN" || cookies[0].HttpOnly {
		t.Fatalf("unexpected cookies: %#v", cookies)
	}
}

func TestSecurityAuditsAreEmptyWithoutScanner(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/api/v1/skills/1/versions/2/security-audit", nil)
	recorder := httptest.NewRecorder()

	newTestHandler().ServeHTTP(recorder, request)

	var response struct {
		Code int   `json:"code"`
		Data []any `json:"data"`
	}
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if recorder.Code != http.StatusOK || response.Code != 0 || response.Data == nil || len(response.Data) != 0 {
		t.Fatalf("unexpected scanner-free response: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestNotFoundUsesEnvelope(t *testing.T) {
	request := httptest.NewRequest(http.MethodGet, "/missing", nil)
	recorder := httptest.NewRecorder()

	newTestHandler().ServeHTTP(recorder, request)

	var response Envelope
	if err := json.NewDecoder(recorder.Body).Decode(&response); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if recorder.Code != http.StatusNotFound || response.Code != http.StatusNotFound {
		t.Fatalf("unexpected response: status=%d body=%s", recorder.Code, recorder.Body.String())
	}
}

func TestRecoveryUsesEnvelope(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	panicHandler := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })
	handler := withRequestID(withRecovery(logger, panicHandler))
	request := httptest.NewRequest(http.MethodGet, "/panic", nil)
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
}

func TestCSRFRejectsMissingHeader(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	request := httptest.NewRequest(http.MethodPost, "/mutation", nil)
	request.AddCookie(&http.Cookie{Name: "XSRF-TOKEN", Value: "csrf-value"})
	response := httptest.NewRecorder()

	withRequestID(withCSRF(next)).ServeHTTP(response, request)

	if response.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", response.Code)
	}
}

func TestCSRFAcceptsMatchingDoubleSubmit(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	request := httptest.NewRequest(http.MethodPost, "/mutation", nil)
	request.AddCookie(&http.Cookie{Name: "XSRF-TOKEN", Value: "csrf-value"})
	request.Header.Set("X-XSRF-TOKEN", "csrf-value")
	response := httptest.NewRecorder()

	withCSRF(next).ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", response.Code)
	}
}

// TestWriteSkillErrorSurfacesInvalidPackageDetail 验证技能包校验失败时，
// 统一错误响应会通过 details 字段携带精确原因（例如 version 缺失/非 semver），
// 让前端能直接展示「version 字段缺失」而非笼统的「技能包或请求参数无效」。
func TestWriteSkillErrorSurfacesInvalidPackageDetail(t *testing.T) {
	err := fmt.Errorf("%w: missing required field \"version\" in SKILL.md frontmatter (expected semver, e.g. 1.0.0)", skill.ErrInvalidPackage)

	request := httptest.NewRequest(http.MethodPost, "/api/web/skills/user-1/publish", nil)
	request.Header.Set("Accept-Language", "zh-CN")
	recorder := httptest.NewRecorder()
	writeSkillError(recorder, request, err)

	if recorder.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", recorder.Code)
	}
	var resp Envelope
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.Details == "" {
		t.Fatalf("expected non-empty details, got %#v", resp)
	}
	if !strings.Contains(resp.Details, "version") {
		t.Fatalf("details=%q should mention version", resp.Details)
	}
	// 成功路径的 details 应为空（omitempty 不输出该字段），保证结构兼容。
	success := httptest.NewRecorder()
	WriteSuccess(success, request, http.StatusOK, "success", nil)
	var ok Envelope
	_ = json.NewDecoder(success.Body).Decode(&ok)
	if ok.Details != "" {
		t.Fatalf("success response should have empty details, got %q", ok.Details)
	}
}

// TestWriteGovernanceErrorSurfacesPromotionConflict 验证提升申请冲突时，
// 统一错误响应通过 details 字段携带精确原因（"该版本已有待审批的提升申请"），
// 而不是笼统的"治理任务状态冲突"，让前端能给出可操作的提示。
func TestWriteGovernanceErrorSurfacesPromotionConflict(t *testing.T) {
	request := httptest.NewRequest(http.MethodPost, "/api/web/promotions", nil)
	request.Header.Set("Accept-Language", "zh-CN")
	recorder := httptest.NewRecorder()

	writeGovernanceError(recorder, request, governance.ErrPromotionDuplicatePending)

	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
	var resp Envelope
	if err := json.NewDecoder(recorder.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !strings.Contains(resp.Details, "待审批") {
		t.Fatalf("details=%q should mention 待审批", resp.Details)
	}
}
