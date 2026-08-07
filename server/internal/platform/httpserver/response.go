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
	// Details 携带错误的精确原因（仅错误响应可能非空，成功响应留空）。
	// 例如技能包校验失败时，msg 给出分类，details 指明具体是哪个字段/规则未通过。
	Details   string    `json:"details,omitempty"`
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

// WriteError 写入与 HTTP 状态码一致的统一错误响应（无具体原因）。
func WriteError(w http.ResponseWriter, r *http.Request, status int, messageKey string) {
	WriteErrorDetail(w, r, status, messageKey, "")
}

// WriteErrorDetail 写入带具体错误原因的统一错误响应。
// detail 为空时与 WriteError 行为一致；非空时填入 details 字段供客户端精确展示。
func WriteErrorDetail(w http.ResponseWriter, r *http.Request, status int, messageKey, detail string) {
	writeJSON(w, status, Envelope{
		Code:      status,
		Message:   localize(r, messageKey),
		Data:      nil,
		Details:   detail,
		Timestamp: time.Now().UTC(),
		RequestID: RequestID(r.Context()),
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
