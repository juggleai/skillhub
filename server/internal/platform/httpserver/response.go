package httpserver

import (
	"encoding/json"
	"net/http"
	"time"
)

// Envelope 是除二进制内容外所有 HTTP API 的统一响应结构。
type Envelope struct {
	Code      int       `json:"code"`
	Message   string    `json:"msg"`
	Data      any       `json:"data"`
	Timestamp time.Time `json:"timestamp"`
	RequestID string    `json:"requestId"`
}

// WriteSuccess 写入符合 Web 契约的成功响应。
func WriteSuccess(w http.ResponseWriter, r *http.Request, status int, messageKey string, data any) {
	writeJSON(w, status, Envelope{
		Code:      0,
		Message:   localize(r, messageKey),
		Data:      data,
		Timestamp: time.Now().UTC(),
		RequestID: RequestID(r.Context()),
	})
}

// WriteError 写入与 HTTP 状态码一致的统一错误响应。
func WriteError(w http.ResponseWriter, r *http.Request, status int, messageKey string) {
	writeJSON(w, status, Envelope{
		Code:      status,
		Message:   localize(r, messageKey),
		Data:      nil,
		Timestamp: time.Now().UTC(),
		RequestID: RequestID(r.Context()),
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
