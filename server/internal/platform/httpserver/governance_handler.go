package httpserver

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/juggle/skillhub/server/internal/auth"
	"github.com/juggle/skillhub/server/internal/governance"
	"github.com/juggle/skillhub/server/internal/skill"
)

type governanceHandler struct {
	authService *auth.Service
	service     *governance.Service
	skills      *skill.Service
}

func registerGovernanceRoutes(router chi.Router, authService *auth.Service, service *governance.Service, skills *skill.Service) {
	if authService == nil || service == nil || skills == nil {
		return
	}
	h := governanceHandler{authService: authService, service: service, skills: skills}
	for _, prefix := range []string{"/api/v1", "/api/web"} {
		router.Get(prefix+"/reviews", h.listReviews)
		router.Get(prefix+"/reviews/{id}", h.getReview)
		router.Get(prefix+"/reviews/{id}/skill-detail", h.reviewSkillDetail)
		router.Get(prefix+"/reviews/{id}/file", h.reviewFile)
		router.Get(prefix+"/reviews/{id}/download", h.reviewDownload)
		router.Post(prefix+"/reviews/{id}/approve", h.reviewDecision(true))
		router.Post(prefix+"/reviews/{id}/reject", h.reviewDecision(false))
		router.Post(prefix+"/reviews/{id}/withdraw", h.withdrawReview)
		router.Get(prefix+"/promotions", h.listPromotions)
		router.Post(prefix+"/promotions", h.submitPromotion)
		router.Get(prefix+"/promotions/{id}", h.getPromotion)
		router.Post(prefix+"/promotions/{id}/approve", h.promotionDecision(true))
		router.Post(prefix+"/promotions/{id}/reject", h.promotionDecision(false))
		router.Post(prefix+"/skills/{namespace}/{slug}/reports", h.submitReport)
		router.Get(prefix+"/notifications", h.listNotifications)
		router.Get(prefix+"/notifications/unread-count", h.unreadCount)
		router.Put(prefix+"/notifications/{id}/read", h.readNotification)
		router.Put(prefix+"/notifications/read-all", h.readAllNotifications)
		router.Delete(prefix+"/notifications/{id}", h.deleteNotification)
		router.Get(prefix+"/notification-preferences", h.getPreferences)
		router.Put(prefix+"/notification-preferences", h.updatePreferences)
		router.Get(prefix+"/governance/summary", h.summary)
		router.Get(prefix+"/governance/inbox", h.inbox)
		router.Get(prefix+"/governance/activity", h.activity)
		router.Get(prefix+"/governance/notifications", h.governanceNotifications)
		router.Post(prefix+"/governance/notifications/{id}/read", h.readGovernanceNotification)
	}
	router.Get("/api/v1/admin/skill-reports", h.listReports)
	router.Post("/api/v1/admin/skill-reports/{id}/resolve", h.reportDecision(true))
	router.Post("/api/v1/admin/skill-reports/{id}/dismiss", h.reportDecision(false))
	router.Get("/api/v1/admin/audit-logs", h.auditLogs)
	router.Post("/api/v1/admin/skills/{id}/hide", h.setSkillHidden(true))
	router.Post("/api/v1/admin/skills/{id}/unhide", h.setSkillHidden(false))
	router.Post("/api/v1/admin/skills/versions/{id}/yank", h.yankVersion)
	router.Post("/api/v1/admin/search/rebuild", h.rebuildSearch)
}

func (h governanceHandler) user(w http.ResponseWriter, r *http.Request, csrf bool) (auth.User, bool) {
	return currentSessionUser(w, r, h.authService, csrf)
}

func (h governanceHandler) administrator(w http.ResponseWriter, r *http.Request, csrf bool, auditAllowed bool) (auth.User, bool) {
	user, ok := h.user(w, r, csrf)
	if !ok {
		return auth.User{}, false
	}
	allowed := slices.Contains(user.PlatformRoles, "SUPER_ADMIN") || slices.Contains(user.PlatformRoles, "SKILL_ADMIN")
	if auditAllowed {
		allowed = allowed || slices.Contains(user.PlatformRoles, "AUDITOR")
	}
	if !allowed {
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
		return auth.User{}, false
	}
	return user, true
}

func (h governanceHandler) listReviews(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	page, size := pageParams(r, 20)
	namespaceID, _ := strconv.ParseInt(r.URL.Query().Get("namespaceId"), 10, 64)
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "PENDING"
	}
	result, err := h.service.ListReviews(r.Context(), user.ID, status, namespaceID, page, size, user.PlatformRoles)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", result)
}

func (h governanceHandler) getReview(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	result, err := h.service.GetReview(r.Context(), user.ID, id, user.PlatformRoles)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", result)
}

func (h governanceHandler) reviewSkillDetail(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	review, err := h.service.GetReview(r.Context(), user.ID, id, user.PlatformRoles)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	detail, err := h.skills.GetDetail(r.Context(), user.ID, review.Namespace, review.SkillSlug, user.PlatformRoles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	versions, err := h.skills.ListVersions(r.Context(), user.ID, review.Namespace, review.SkillSlug, user.PlatformRoles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	files, err := h.skills.ListFiles(r.Context(), user.ID, review.Namespace, review.SkillSlug, review.Version, user.PlatformRoles)
	if err != nil {
		writeSkillError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", map[string]any{
		"skill": detail, "versions": versions, "files": files, "activeVersion": review.Version,
		"downloadUrl": "/api/web/reviews/" + strconv.FormatInt(id, 10) + "/download",
	})
}

func (h governanceHandler) reviewFile(w http.ResponseWriter, r *http.Request) {
	h.openReviewContent(w, r, false)
}

func (h governanceHandler) reviewDownload(w http.ResponseWriter, r *http.Request) {
	h.openReviewContent(w, r, true)
}

func (h governanceHandler) openReviewContent(w http.ResponseWriter, r *http.Request, bundle bool) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	stream, contentType, err := h.service.OpenReviewFile(r.Context(), user.ID, id, r.URL.Query().Get("path"), bundle, user.PlatformRoles)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	defer stream.Close()
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.Copy(w, stream)
}

func (h governanceHandler) reviewDecision(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := h.user(w, r, true)
		if !ok {
			return
		}
		id, ok := governanceID(w, r)
		if !ok {
			return
		}
		var request struct {
			Comment string `json:"comment"`
		}
		if !decodeJSON(w, r, &request) {
			return
		}
		if err := h.service.DecideReview(r.Context(), user.ID, id, approve, request.Comment, RequestID(r.Context()), user.PlatformRoles); err != nil {
			writeGovernanceError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
	}
}

func (h governanceHandler) withdrawReview(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	if err := h.service.WithdrawReview(r.Context(), user.ID, id); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) submitPromotion(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	var request struct {
		SourceSkillID     int64 `json:"sourceSkillId"`
		SourceVersionID   int64 `json:"sourceVersionId"`
		TargetNamespaceID int64 `json:"targetNamespaceId"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.service.SubmitPromotion(r.Context(), user.ID, request.SourceSkillID, request.SourceVersionID, request.TargetNamespaceID); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) listPromotions(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, false); !ok {
		return
	}
	page, size := pageParams(r, 20)
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "PENDING"
	}
	result, err := h.service.ListPromotions(r.Context(), status, page, size)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", result)
}

func (h governanceHandler) getPromotion(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, false); !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	result, err := h.service.GetPromotion(r.Context(), id)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", result)
}

func (h governanceHandler) promotionDecision(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := h.administrator(w, r, true, false)
		if !ok {
			return
		}
		id, ok := governanceID(w, r)
		if !ok {
			return
		}
		var request struct {
			Comment string `json:"comment"`
		}
		if !decodeJSON(w, r, &request) {
			return
		}
		if err := h.service.DecidePromotion(r.Context(), user.ID, id, approve, request.Comment, RequestID(r.Context()), user.PlatformRoles); err != nil {
			writeGovernanceError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
	}
}

func (h governanceHandler) submitReport(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	var request struct {
		Reason  string `json:"reason"`
		Details string `json:"details"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.service.SubmitReport(r.Context(), user.ID, chi.URLParam(r, "namespace"), chi.URLParam(r, "slug"), request.Reason, request.Details); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) listReports(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, false); !ok {
		return
	}
	page, size := pageParams(r, 20)
	status := r.URL.Query().Get("status")
	if status == "" {
		status = "PENDING"
	}
	result, err := h.service.ListReports(r.Context(), status, page, size)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", result)
}

func (h governanceHandler) reportDecision(resolve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := h.administrator(w, r, true, false)
		if !ok {
			return
		}
		id, ok := governanceID(w, r)
		if !ok {
			return
		}
		var request struct {
			Comment     string `json:"comment"`
			Disposition string `json:"disposition"`
		}
		if !decodeJSON(w, r, &request) {
			return
		}
		if request.Disposition == "" {
			request.Disposition = "RESOLVE_ONLY"
		}
		if err := h.service.DecideReport(r.Context(), user.ID, id, resolve, request.Disposition, request.Comment, RequestID(r.Context()), user.PlatformRoles); err != nil {
			writeGovernanceError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
	}
}

func (h governanceHandler) summary(w http.ResponseWriter, r *http.Request) {
	user, ok := h.administrator(w, r, false, false)
	if !ok {
		return
	}
	value, err := h.service.GetSummary(r.Context(), user.ID)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", value)
}

func (h governanceHandler) inbox(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, false); !ok {
		return
	}
	page, size := pageParams(r, 20)
	value, err := h.service.ListInbox(r.Context(), r.URL.Query().Get("type"), page, size)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", value)
}

func (h governanceHandler) activity(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, true); !ok {
		return
	}
	page, size := pageParams(r, 20)
	value, err := h.service.ListActivity(r.Context(), page, size)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", value)
}

func (h governanceHandler) listNotifications(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	page, size := pageParams(r, 20)
	value, err := h.service.ListNotifications(r.Context(), user.ID, r.URL.Query().Get("category"), page, size)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", value)
}

func (h governanceHandler) governanceNotifications(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, false); !ok {
		return
	}
	h.listNotifications(w, r)
}

func (h governanceHandler) unreadCount(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	count, err := h.service.UnreadCount(r.Context(), user.ID)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", map[string]int64{"count": count})
}

func (h governanceHandler) readNotification(w http.ResponseWriter, r *http.Request) {
	h.markNotificationRead(w, r, false)
}

func (h governanceHandler) readGovernanceNotification(w http.ResponseWriter, r *http.Request) {
	h.markNotificationRead(w, r, true)
}

func (h governanceHandler) markNotificationRead(w http.ResponseWriter, r *http.Request, returnValue bool) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	value, err := h.service.MarkNotificationRead(r.Context(), user.ID, id)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	if returnValue {
		WriteSuccess(w, r, http.StatusOK, "governance.updated", value)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) readAllNotifications(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	count, err := h.service.MarkAllNotificationsRead(r.Context(), user.ID)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", map[string]int64{"count": count})
}

func (h governanceHandler) deleteNotification(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	if err := h.service.DeleteReadNotification(r.Context(), user.ID, id); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) getPreferences(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, false)
	if !ok {
		return
	}
	values, err := h.service.GetPreferences(r.Context(), user.ID)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", values)
}

func (h governanceHandler) updatePreferences(w http.ResponseWriter, r *http.Request) {
	user, ok := h.user(w, r, true)
	if !ok {
		return
	}
	var request struct {
		Preferences []governance.Preference `json:"preferences"`
	}
	if !decodeJSON(w, r, &request) {
		return
	}
	if err := h.service.UpdatePreferences(r.Context(), user.ID, request.Preferences); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) auditLogs(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.administrator(w, r, false, true); !ok {
		return
	}
	page, size := pageParams(r, 20)
	query := r.URL.Query()
	value, err := h.service.ListAuditLogs(r.Context(), query.Get("action"), query.Get("userId"), query.Get("requestId"), query.Get("ipAddress"), query.Get("resourceType"), query.Get("resourceId"), query.Get("startTime"), query.Get("endTime"), page, size)
	if err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.read", value)
}

func (h governanceHandler) setSkillHidden(hidden bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user, ok := h.administrator(w, r, true, false)
		if !ok {
			return
		}
		id, ok := governanceID(w, r)
		if !ok {
			return
		}
		if err := h.service.SetSkillHidden(r.Context(), user.ID, id, hidden, RequestID(r.Context()), user.PlatformRoles); err != nil {
			writeGovernanceError(w, r, err)
			return
		}
		WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
	}
}

func (h governanceHandler) yankVersion(w http.ResponseWriter, r *http.Request) {
	user, ok := h.administrator(w, r, true, false)
	if !ok {
		return
	}
	id, ok := governanceID(w, r)
	if !ok {
		return
	}
	if err := h.service.YankVersion(r.Context(), user.ID, id, RequestID(r.Context()), user.PlatformRoles); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func (h governanceHandler) rebuildSearch(w http.ResponseWriter, r *http.Request) {
	user, ok := h.administrator(w, r, true, false)
	if !ok {
		return
	}
	if err := h.service.RebuildSearchIndex(r.Context(), user.PlatformRoles); err != nil {
		writeGovernanceError(w, r, err)
		return
	}
	WriteSuccess(w, r, http.StatusOK, "governance.updated", nil)
}

func governanceID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, r, http.StatusBadRequest, "governance.invalid")
		return 0, false
	}
	return id, true
}

func writeGovernanceError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, governance.ErrInvalidInput):
		WriteErrorDetail(w, r, http.StatusBadRequest, "governance.invalid", governanceErrorMessage(err))
	case errors.Is(err, governance.ErrNotFound):
		WriteError(w, r, http.StatusNotFound, "governance.not_found")
	case errors.Is(err, governance.ErrForbidden):
		WriteError(w, r, http.StatusForbidden, "auth.forbidden")
	case errors.Is(err, governance.ErrConflict):
		// TIPS: ErrConflict 含多个子类（如提升申请的"重复 PENDING"/"已提升过"），
		// 把 err.Error() 剥掉哨兵前缀后的具体原因透传给前端，避免笼统的"治理任务状态冲突"。
		WriteErrorDetail(w, r, http.StatusConflict, "governance.conflict", governanceErrorMessage(err))
	default:
		// TIPS: 兜底 500 必须记 ERROR 日志（含 requestId），否则会出现像 ListInbox 那样
		// "请求完成 INFO 正常打、但真正的 SQL 错误完全静默"的难排查场景。
		slog.Error("治理接口发生未分类错误",
			"requestId", RequestID(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"error", err.Error(),
		)
		WriteError(w, r, http.StatusInternalServerError, "internal_error")
	}
}

// governanceErrorMessage 从 governance 包的错误中剥掉哨兵前缀，
// 提取面向用户的具体原因（如"该版本已有待审批的提升申请"）。
// 若 err 未携带额外信息则返回空串，由 WriteErrorDetail 当作无 details 处理。
//
// TIPS: 子类哨兵必须先于父类哨兵检查。例如 ErrPromotionDuplicatePending
// 的 Error() 是 "治理状态冲突: 该版本已有待审批的提升申请"，若先匹配 ErrConflict
// ("治理状态冲突") 会落入"无附加信息"分支返回空，把精确原因吞掉。
func governanceErrorMessage(err error) string {
	if err == nil {
		return ""
	}
	// 顺序敏感：子类在前，父类（ErrConflict/ErrInvalidInput）在后。
	sentinels := []error{
		governance.ErrPromotionDuplicatePending,
		governance.ErrPromotionAlreadyPromoted,
		governance.ErrConflict,
		governance.ErrInvalidInput,
	}
	msg := err.Error()
	for _, sent := range sentinels {
		prefix := sent.Error() + ": "
		if after, ok := strings.CutPrefix(msg, prefix); ok {
			return after
		}
	}
	// err 恰好等于某个哨兵（无附加信息），返回空让前端走 i18n 兜底。
	return ""
}
