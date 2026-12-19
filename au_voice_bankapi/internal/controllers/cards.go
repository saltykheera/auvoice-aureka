package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"bank-backend/internal/control"
	"bank-backend/internal/models"
)

type CardsController struct {
	db *sql.DB
}

func NewCardsController(db *sql.DB) *CardsController {
	return &CardsController{db: db}
}

func (c *CardsController) BlockDebitCard(w http.ResponseWriter, r *http.Request) {
	c.blockCard(w, r, "debit_cards", "POST /api/v1/customers/{cif_id}/debit-cards/block", "block_debit_card")
}

func (c *CardsController) UnblockDebitCard(w http.ResponseWriter, r *http.Request) {
	c.unblockCard(w, r, "debit_cards", "POST /api/v1/customers/{cif_id}/debit-cards/unblock", "unblock_debit_card")
}

func (c *CardsController) BlockCreditCard(w http.ResponseWriter, r *http.Request) {
	c.blockCard(w, r, "credit_cards", "POST /api/v1/customers/{cif_id}/credit-cards/block", "block_credit_card")
}

func (c *CardsController) UnblockCreditCard(w http.ResponseWriter, r *http.Request) {
	c.unblockCard(w, r, "credit_cards", "POST /api/v1/customers/{cif_id}/credit-cards/unblock", "unblock_credit_card")
}

func (c *CardsController) blockCard(w http.ResponseWriter, r *http.Request, table, sysCall, intent string) {
	cifID := control.AuthenticatedCIF(r)

	var req models.CardBlockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "invalid JSON body"})
		return
	}
	if !req.Confirmed {
		control.RecordAudit(c.db, models.AuditLog{
			CIFID:      cifID,
			Intent:     intent,
			Confirmed:  false,
			SystemCall: sysCall,
			Outcome:    "BLOCKED_BY_CONTROL_LAYER",
			ErrorMsg:   "explicit confirmation required",
		})
		models.WriteJSON(w, http.StatusPreconditionRequired, models.APIResponse{
			Success: false,
			Error:   "explicit confirmation (confirmed: true) is required before blocking a card",
		})
		return
	}

	cardID, last4, _, httpStatus, errMsg := resolveCustomerCard(r.Context(), c.db, table, cifID, strings.TrimSpace(req.CardLast4))
	if errMsg != "" {
		models.WriteJSON(w, httpStatus, models.APIResponse{Success: false, Error: errMsg})
		return
	}

	blockType := strings.ToUpper(strings.TrimSpace(req.BlockType))
	status := "BLOCKED_TEMPORARY"
	if blockType == "PERMANENT" {
		status = "BLOCKED_PERMANENT"
	} else if blockType != "" && blockType != "TEMPORARY" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "block_type must be TEMPORARY or PERMANENT"})
		return
	}

	_, err := c.db.ExecContext(r.Context(),
		`UPDATE `+table+` SET status = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
		status, cardID,
	)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	control.RecordAudit(c.db, models.AuditLog{
		CIFID:      cifID,
		Intent:     intent,
		Confirmed:  true,
		SystemCall: sysCall,
		Outcome:    status,
	})

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]string{
			"cif_id":     cifID,
			"card_last4": last4,
			"status":     status,
		},
	})
}

func (c *CardsController) unblockCard(w http.ResponseWriter, r *http.Request, table, sysCall, intent string) {
	cifID := control.AuthenticatedCIF(r)

	var req models.CardUnblockRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "invalid JSON body"})
		return
	}
	if !req.Confirmed {
		models.WriteJSON(w, http.StatusPreconditionRequired, models.APIResponse{
			Success: false,
			Error:   "explicit confirmation (confirmed: true) is required before unblocking a card",
		})
		return
	}

	cardID, last4, currentStatus, httpStatus, errMsg := resolveCustomerCard(r.Context(), c.db, table, cifID, strings.TrimSpace(req.CardLast4))
	if errMsg != "" {
		models.WriteJSON(w, httpStatus, models.APIResponse{Success: false, Error: errMsg})
		return
	}
	if currentStatus == "BLOCKED_PERMANENT" {
		models.WriteJSON(w, http.StatusConflict, models.APIResponse{
			Success: false,
			Error:   "permanently blocked card cannot be unblocked",
		})
		return
	}

	_, err := c.db.ExecContext(r.Context(),
		`UPDATE `+table+` SET status = 'ACTIVE', updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
		cardID,
	)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	control.RecordAudit(c.db, models.AuditLog{
		CIFID:      cifID,
		Intent:     intent,
		Confirmed:  true,
		SystemCall: sysCall,
		Outcome:    "ACTIVE",
	})

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]string{
			"cif_id":     cifID,
			"card_last4": last4,
			"status":     "ACTIVE",
		},
	})
}

func (c *CardsController) UpdateDebitControls(w http.ResponseWriter, r *http.Request) {
	cifID := control.AuthenticatedCIF(r)

	var req models.DebitControlsRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "invalid JSON body"})
		return
	}
	if !req.Confirmed {
		models.WriteJSON(w, http.StatusPreconditionRequired, models.APIResponse{
			Success: false,
			Error:   "explicit confirmation (confirmed: true) is required to update card controls",
		})
		return
	}

	cardID, last4, _, httpStatus, errMsg := resolveCustomerCard(r.Context(), c.db, "debit_cards", cifID, strings.TrimSpace(req.CardLast4))
	if errMsg != "" {
		models.WriteJSON(w, httpStatus, models.APIResponse{Success: false, Error: errMsg})
		return
	}

	var ecom, pos, atm int
	err := c.db.QueryRowContext(r.Context(),
		`SELECT ecom_enabled, pos_enabled, atm_enabled FROM debit_cards WHERE id = ?`, cardID,
	).Scan(&ecom, &pos, &atm)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	if req.ECOMEnabled != nil {
		ecom = boolToInt(*req.ECOMEnabled)
	}
	if req.POSEnabled != nil {
		pos = boolToInt(*req.POSEnabled)
	}
	if req.ATMEnabled != nil {
		atm = boolToInt(*req.ATMEnabled)
	}

	_, err = c.db.ExecContext(r.Context(),
		`UPDATE debit_cards SET ecom_enabled = ?, pos_enabled = ?, atm_enabled = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now') WHERE id = ?`,
		ecom, pos, atm, cardID,
	)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	control.RecordAudit(c.db, models.AuditLog{
		CIFID:      cifID,
		Intent:     "update_debit_controls",
		Confirmed:  true,
		SystemCall: "PATCH /api/v1/customers/{cif_id}/debit-cards/controls",
		Outcome:    "SUCCESS",
	})

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]any{
			"cif_id":       cifID,
			"card_last4":   last4,
			"ecom_enabled": ecom == 1,
			"pos_enabled":  pos == 1,
			"atm_enabled":  atm == 1,
		},
	})
}

func resolveCustomerCard(ctx context.Context, conn *sql.DB, table, cifID, cardLast4 string) (int64, string, string, int, string) {
	query := `SELECT id, card_last4, status FROM ` + table + ` WHERE cif_id = ?`
	args := []any{cifID}
	if cardLast4 != "" {
		query += ` AND card_last4 = ?`
		args = append(args, cardLast4)
	}

	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return 0, "", "", http.StatusInternalServerError, err.Error()
	}
	defer rows.Close()

	type cardRow struct {
		id     int64
		last4  string
		status string
	}
	var matches []cardRow
	for rows.Next() {
		var row cardRow
		if err := rows.Scan(&row.id, &row.last4, &row.status); err != nil {
			return 0, "", "", http.StatusInternalServerError, err.Error()
		}
		matches = append(matches, row)
	}
	if err := rows.Err(); err != nil {
		return 0, "", "", http.StatusInternalServerError, err.Error()
	}

	if len(matches) == 0 {
		return 0, "", "", http.StatusNotFound, "card not found for customer"
	}
	if len(matches) > 1 {
		return 0, "", "", http.StatusBadRequest, "multiple cards found; specify card_last4"
	}
	return matches[0].id, matches[0].last4, matches[0].status, http.StatusOK, ""
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
