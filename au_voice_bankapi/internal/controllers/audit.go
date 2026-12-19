package controllers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"bank-backend/internal/control"
	"bank-backend/internal/models"
)

type AuditController struct {
	db *sql.DB
}

func NewAuditController(db *sql.DB) *AuditController {
	return &AuditController{db: db}
}

func (a *AuditController) CreateLog(w http.ResponseWriter, r *http.Request) {
	var entry models.AuditLog
	if err := json.NewDecoder(r.Body).Decode(&entry); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "invalid JSON body"})
		return
	}
	control.RecordAudit(a.db, entry)
	models.WriteJSON(w, http.StatusCreated, models.APIResponse{Success: true, Data: map[string]string{"status": "logged"}})
}

func (a *AuditController) ListLogs(w http.ResponseWriter, r *http.Request) {
	cifFilter := strings.TrimSpace(r.URL.Query().Get("cif_id"))
	query := `SELECT id, timestamp, cif_id, intent, confirmed, system_call, outcome, error_msg, escalated FROM audit_logs`
	var args []any
	if cifFilter != "" {
		query += ` WHERE cif_id = ?`
		args = append(args, cifFilter)
	}
	query += ` ORDER BY id DESC LIMIT 50`

	rows, err := a.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	logs := make([]models.AuditLog, 0)
	for rows.Next() {
		var l models.AuditLog
		var conf, esc int
		if err := rows.Scan(&l.ID, &l.Timestamp, &l.CIFID, &l.Intent, &conf, &l.SystemCall, &l.Outcome, &l.ErrorMsg, &esc); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		l.Confirmed = conf == 1
		l.Escalated = esc == 1
		logs = append(logs, l)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: logs})
}
