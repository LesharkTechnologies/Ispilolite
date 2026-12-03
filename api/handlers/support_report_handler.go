package handlers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"ispilolite/api/dto"
	"ispilolite/internal/validation"
	"ispilolite/pkg/database"
)

type SupportReportHandler struct{ db *sql.DB }

func NewSupportReportHandler() (*SupportReportHandler, error) {
	db, err := database.MustWriter()
	if err != nil {
		return nil, err
	}
	return &SupportReportHandler{db: db}, nil
}

var supportPhonePattern = regexp.MustCompile(`^\+?[0-9]{7,15}$`)

func (h *SupportReportHandler) Create(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Type         string                 `json:"type"`
		Title        string                 `json:"title"`
		Description  string                 `json:"description"`
		TargetUserID string                 `json:"target_user_id"`
		TargetPhone  string                 `json:"target_phone"`
		EvidenceURLs []string               `json:"evidence_urls"`
		AppContext   map[string]interface{} `json:"app_context"`
	}
	if decodeJSON(w, r, &input) != nil {
		respondWithError(w, 400, "invalid report payload")
		return
	}
	kind := strings.ToLower(strings.TrimSpace(input.Type))
	title := strings.TrimSpace(input.Title)
	description := strings.TrimSpace(input.Description)
	targetID := strings.TrimSpace(input.TargetUserID)
	phone := strings.ReplaceAll(strings.TrimSpace(input.TargetPhone), " ", "")
	if kind != "bug" && kind != "fraud" && kind != "feature" {
		respondWithError(w, 400, "type must be bug, fraud, or feature")
		return
	}
	if len(title) < 5 || len(title) > 160 || len(description) < 10 || len(description) > 5000 {
		respondWithError(w, 400, "title or description length is invalid")
		return
	}
	if kind == "fraud" && targetID == "" && phone == "" {
		respondWithError(w, 400, "fraud reports require an account or phone number")
		return
	}
	if phone != "" && !supportPhonePattern.MatchString(phone) {
		respondWithError(w, 400, "target_phone is invalid")
		return
	}
	if targetID != "" {
		if _, err := uuid.Parse(targetID); err != nil {
			respondWithError(w, 400, "target_user_id is invalid")
			return
		}
		if targetID == userIDFromContext(r.Context()) {
			respondWithError(w, http.StatusBadRequest, "you cannot report your own account")
			return
		}
		var exists bool
		if err := h.db.QueryRowContext(r.Context(), `SELECT EXISTS(SELECT 1 FROM users WHERE id=$1 AND deleted_at IS NULL)`, targetID).Scan(&exists); err != nil {
			respondWithInternalError(w, err)
			return
		}
		if !exists {
			var resolvedID string
			if resolveErr := h.db.QueryRowContext(r.Context(), `SELECT user_id::text FROM technicians WHERE id=$1`, targetID).Scan(&resolvedID); resolveErr == nil && resolvedID != "" {
				targetID = resolvedID
				exists = true
			}
		}
		if !exists {
			respondWithError(w, http.StatusBadRequest, "reported account was not found")
			return
		}
		if targetID == userIDFromContext(r.Context()) {
			respondWithError(w, http.StatusBadRequest, "you cannot report your own account")
			return
		}
	}
	urls, err := validation.MediaURLs(input.EvidenceURLs, 5)
	if err != nil {
		respondWithError(w, 400, err.Error())
		return
	}
	contextJSON, _ := json.Marshal(input.AppContext)
	evidenceJSON, _ := json.Marshal(urls)
	id := uuid.NewString()
	_, err = h.db.ExecContext(r.Context(), `INSERT INTO support_reports(id,reporter_id,report_type,title,description,target_user_id,target_phone,evidence_urls,app_context)
		VALUES($1,$2,$3,$4,$5,NULLIF($6,'')::uuid,$7,$8,$9)`, id, userIDFromContext(r.Context()), kind, title, description, targetID, phone, evidenceJSON, contextJSON)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "support_report.create", "CREATE", "support_report", id, "User submitted "+kind+" report", true, map[string]interface{}{"type": kind})
	respondWithJSON(w, http.StatusCreated, dto.APIResponse{Success: true, Message: "report submitted", Data: map[string]string{"id": id, "status": "submitted"}})
}

func (h *SupportReportHandler) Mine(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db.QueryContext(r.Context(), `SELECT id,report_type,title,description,status,admin_action,admin_note,evidence_urls,created_at,updated_at FROM support_reports WHERE reporter_id=$1 ORDER BY created_at DESC LIMIT 100`, userIDFromContext(r.Context()))
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	defer rows.Close()
	items := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, kind, title, description, status, action, note string
		var evidence []byte
		var created, updated time.Time
		if rows.Scan(&id, &kind, &title, &description, &status, &action, &note, &evidence, &created, &updated) != nil {
			continue
		}
		var urls []string
		_ = json.Unmarshal(evidence, &urls)
		items = append(items, map[string]interface{}{"id": id, "type": kind, "title": title, "description": description, "status": status, "admin_action": action, "admin_note": note, "evidence_urls": urls, "created_at": created, "updated_at": updated})
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: items})
}

func (h *SupportReportHandler) AdminList(w http.ResponseWriter, r *http.Request) {
	status := strings.TrimSpace(r.URL.Query().Get("status"))
	kind := strings.TrimSpace(r.URL.Query().Get("type"))
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	rows, err := h.db.QueryContext(r.Context(), `SELECT sr.id,sr.reporter_id,COALESCE(u.name,''),sr.report_type,sr.title,sr.description,COALESCE(sr.target_user_id::text,''),sr.target_phone,sr.evidence_urls,sr.app_context,sr.priority,sr.status,sr.admin_action,sr.admin_note,sr.created_at,sr.updated_at
		FROM support_reports sr JOIN users u ON u.id=sr.reporter_id WHERE ($1='' OR sr.status=$1) AND ($2='' OR sr.report_type=$2) AND ($3='' OR sr.title ILIKE '%'||$3||'%' OR sr.description ILIKE '%'||$3||'%') ORDER BY CASE sr.priority WHEN 'critical' THEN 0 WHEN 'high' THEN 1 ELSE 2 END,sr.created_at DESC LIMIT 200`, status, kind, query)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	defer rows.Close()
	items := make([]map[string]interface{}, 0)
	for rows.Next() {
		var id, reporterID, reporterName, typ, title, description, targetID, phone, priority, state, action, note string
		var evidence, appContext []byte
		var created, updated time.Time
		if rows.Scan(&id, &reporterID, &reporterName, &typ, &title, &description, &targetID, &phone, &evidence, &appContext, &priority, &state, &action, &note, &created, &updated) != nil {
			continue
		}
		var urls []string
		var context map[string]interface{}
		_ = json.Unmarshal(evidence, &urls)
		_ = json.Unmarshal(appContext, &context)
		items = append(items, map[string]interface{}{"id": id, "reporter_id": reporterID, "reporter_name": reporterName, "type": typ, "title": title, "description": description, "target_user_id": targetID, "target_phone": phone, "evidence_urls": urls, "app_context": context, "priority": priority, "status": state, "admin_action": action, "admin_note": note, "created_at": created, "updated_at": updated})
	}
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Data: items})
}

func (h *SupportReportHandler) AdminUpdate(w http.ResponseWriter, r *http.Request) {
	id := pathParam(r.URL.Path, "/api/v1/admin/support-reports/")
	var input struct {
		Status   string `json:"status"`
		Action   string `json:"action"`
		Priority string `json:"priority"`
		Note     string `json:"note"`
	}
	if id == "" || decodeJSON(w, r, &input) != nil {
		respondWithError(w, 400, "invalid update")
		return
	}
	status := strings.ToLower(strings.TrimSpace(input.Status))
	action := strings.ToLower(strings.TrimSpace(input.Action))
	priority := strings.ToLower(strings.TrimSpace(input.Priority))
	note := strings.TrimSpace(input.Note)
	validStatus := map[string]bool{"submitted": true, "triaged": true, "in_progress": true, "resolved": true, "rejected": true, "duplicate": true}
	validAction := map[string]bool{"none": true, "investigate": true, "request_information": true, "fix_scheduled": true, "feature_planned": true, "account_monitored": true, "account_suspended": true, "no_action": true}
	validPriority := map[string]bool{"low": true, "normal": true, "high": true, "critical": true}
	if !validStatus[status] || !validAction[action] || !validPriority[priority] || len(note) > 4000 {
		respondWithError(w, 400, "invalid status, action, priority, or note")
		return
	}
	tx, err := h.db.BeginTx(r.Context(), nil)
	if err != nil {
		respondWithInternalError(w, err)
		return
	}
	defer tx.Rollback()
	var reporterID, targetID string
	err = tx.QueryRowContext(r.Context(), `UPDATE support_reports SET status=$1,admin_action=$2,priority=$3,admin_note=$4,reviewed_by=$5,reviewed_at=now(),updated_at=now() WHERE id=$6 RETURNING reporter_id::text,COALESCE(target_user_id::text,'')`, status, action, priority, note, userIDFromContext(r.Context()), id).Scan(&reporterID, &targetID)
	if err != nil {
		respondWithError(w, 404, "report not found")
		return
	}
	if action == "account_suspended" && targetID != "" {
		_, _ = tx.ExecContext(r.Context(), `UPDATE users SET status='suspended',updated_at=now() WHERE id=$1`, targetID)
		_, _ = tx.ExecContext(r.Context(), `UPDATE auth_sessions SET revoked_at=now() WHERE user_id=$1 AND revoked_at IS NULL`, targetID)
	}
	if action == "account_monitored" && targetID != "" {
		_, _ = tx.ExecContext(r.Context(), `INSERT INTO user_monitoring(user_id,reason,added_by,active) VALUES($1,$2,$3,true) ON CONFLICT(user_id) DO UPDATE SET reason=EXCLUDED.reason,added_by=EXCLUDED.added_by,active=true,updated_at=now()`, targetID, note, userIDFromContext(r.Context()))
	}
	_, _ = tx.ExecContext(r.Context(), `INSERT INTO notifications(id,user_id,type,title,message,data,created_at) VALUES(gen_random_uuid(),$1,'support_report_updated','Report updated',$2,jsonb_build_object('support_report_id',$3,'status',$4,'admin_action',$5,'destination','/support/reports'),now())`, reporterID, "Your report status is now "+status, id, status, action)
	if err = tx.Commit(); err != nil {
		respondWithInternalError(w, err)
		return
	}
	recordAudit(r, "support_report.review", "UPDATE", "support_report", id, "Admin updated report to "+status+" with "+action, true, nil)
	respondWithJSON(w, 200, dto.APIResponse{Success: true, Message: "report updated"})
}
