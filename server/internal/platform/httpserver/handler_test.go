package httpserver

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/juggle/skillhub/server/internal/platform/config"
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
