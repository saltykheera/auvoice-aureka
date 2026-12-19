package controllers

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"bank-backend/internal/control"
	"bank-backend/internal/models"
)

type AuthController struct {
	db       *sql.DB
	sessions *control.SessionStore
}

func NewAuthController(db *sql.DB, sessions *control.SessionStore) *AuthController {
	return &AuthController{db: db, sessions: sessions}
}

// Verify authenticates a customer by full name + mobile number and returns a Bearer token + full customer context.
func (a *AuthController) Verify(w http.ResponseWriter, r *http.Request) {
	var req models.AuthVerifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "invalid JSON body"})
		return
	}

	name := normalizeName(req.ResolvedName())
	mobile := req.ResolvedMobile()
	if name == "" || mobile == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "customer_name and mobile_no are required",
		})
		return
	}

	var cifID, dbName string
	err := a.db.QueryRowContext(r.Context(),
		`SELECT cif_id, customer_name FROM customers WHERE mobile_no = ? AND LOWER(TRIM(customer_name)) = LOWER(?)`,
		mobile, name,
	).Scan(&cifID, &dbName)
	if err != nil {
		control.RecordAudit(a.db, models.AuditLog{
			Intent:     "auth_verify",
			SystemCall: "POST /api/v1/auth/verify",
			Outcome:    "FAILED",
			ErrorMsg:   "name and mobile_no did not match",
		})
		models.WriteJSON(w, http.StatusUnauthorized, models.APIResponse{
			Success: false,
			Error:   "verification failed: name and mobile number do not match",
		})
		return
	}

	token, err := a.sessions.IssueToken(cifID)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: "failed to issue session token"})
		return
	}

	ctxBundle, err := LoadCustomerContext(r.Context(), a.db, cifID)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: "failed to load customer context"})
		return
	}

	control.RecordAudit(a.db, models.AuditLog{
		CIFID:      cifID,
		Intent:     "auth_verify",
		Confirmed:  true,
		SystemCall: "POST /api/v1/auth/verify",
		Outcome:    "SUCCESS",
	})

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: models.AuthVerifyResponse{
			Verified:     true,
			Token:        token,
			CIFID:        cifID,
			CustomerName: dbName,
			Context:      ctxBundle,
		},
	})
}

func normalizeName(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
