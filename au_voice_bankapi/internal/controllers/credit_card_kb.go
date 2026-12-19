package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"bank-backend/internal/models"
)

type CreditCardKBController struct {
	db *sql.DB
}

func NewCreditCardKBController(db *sql.DB) *CreditCardKBController {
	return &CreditCardKBController{db: db}
}

func (cc *CreditCardKBController) ensureDB(w http.ResponseWriter) bool {
	if cc.db == nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "rates database is not available",
		})
		return false
	}
	return true
}

func (cc *CreditCardKBController) Details(w http.ResponseWriter, r *http.Request) {
	if !cc.ensureDB(w) {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	if name == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "name query parameter is required",
		})
		return
	}

	section := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("section")))
	if section == "faqs" {
		section = "faq"
	}
	validSections := map[string]bool{
		"": true, "all": true,
		"eligibility": true, "fees": true, "features": true,
		"rewards": true, "lounge": true, "emi": true,
		"insurance": true, "welcome": true, "faq": true,
	}
	if !validSections[section] {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "invalid section; valid sections: eligibility, fees, features, rewards, lounge, emi, insurance, welcome, faq",
		})
		return
	}

	cardID, cardName, cardNorm, aliases, payload, err := cc.resolveCardKB(r.Context(), name)
	if errors.Is(err, sql.ErrNoRows) {
		models.WriteJSON(w, http.StatusNotFound, models.APIResponse{
			Success: false,
			Error:   "credit card knowledge base entry not found",
		})
		return
	}
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	if section != "" && section != "all" {
		var sections map[string]json.RawMessage
		if err := json.Unmarshal([]byte(payload), &sections); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		models.WriteJSON(w, http.StatusOK, models.APIResponse{
			Success: true,
			Data: map[string]any{
				"card_id":        cardID,
				"card_name":      cardName,
				"card_name_norm": cardNorm,
				"aliases":        aliases,
				"section":        section,
				"data":           sections[section],
			},
		})
		return
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]any{
			"card_id":        cardID,
			"card_name":      cardName,
			"card_name_norm": cardNorm,
			"aliases":        aliases,
			"details":        json.RawMessage(payload),
		},
	})
}

func (cc *CreditCardKBController) Search(w http.ResponseWriter, r *http.Request) {
	if !cc.ensureDB(w) {
		return
	}
	rawQ := strings.TrimSpace(r.URL.Query().Get("q"))
	if rawQ == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "q query parameter is required",
		})
		return
	}
	tokens := extractAssetSearchTokens(rawQ)
	if len(tokens) == 0 {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "q must contain alphanumeric characters",
		})
		return
	}
	limit := parseLimitParam(r, 5, 25)

	results, err := cc.runFTS(r.Context(), strings.Join(tokens, " "), limit)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	if len(results) == 0 && len(tokens) > 1 {
		results, err = cc.runFTS(r.Context(), strings.Join(tokens, " OR "), limit)
		if err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: results})
}

func (cc *CreditCardKBController) resolveCardKB(ctx context.Context, rawName string) (int64, string, string, string, string, error) {
	norm := normalizeCardQuery(rawName)
	var cardID int64
	var cardName, cardNorm, aliases, payload string

	err := cc.db.QueryRowContext(ctx, `
		SELECT card_id, card_name, card_name_norm, aliases, payload
		FROM credit_card_kb
		WHERE LOWER(card_name_norm) = LOWER(?)
		   OR (' ' || LOWER(aliases) || ' ') LIKE '% ' || LOWER(?) || ' %'
		   OR LOWER(card_name) LIKE '%' || LOWER(?) || '%'
		LIMIT 1`, norm, norm, rawName,
	).Scan(&cardID, &cardName, &cardNorm, &aliases, &payload)
	if err == nil {
		return cardID, cardName, cardNorm, aliases, payload, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, "", "", "", "", err
	}

	tokens := extractAssetSearchTokens(rawName)
	if len(tokens) == 0 {
		return 0, "", "", "", "", sql.ErrNoRows
	}
	err = cc.db.QueryRowContext(ctx, `
		SELECT kb.card_id, kb.card_name, kb.card_name_norm, kb.aliases, kb.payload
		FROM credit_card_kb_fts f
		JOIN credit_card_kb kb ON kb.card_id = f.card_id
		WHERE credit_card_kb_fts MATCH ?
		ORDER BY bm25(credit_card_kb_fts) ASC
		LIMIT 1`, strings.Join(tokens, " "),
	).Scan(&cardID, &cardName, &cardNorm, &aliases, &payload)
	return cardID, cardName, cardNorm, aliases, payload, err
}

type creditCardSearchItem struct {
	CardID       int64           `json:"card_id"`
	CardName     string          `json:"card_name"`
	CardNameNorm string          `json:"card_name_norm"`
	Aliases      string          `json:"aliases"`
	BM25Rank     float64         `json:"bm25_rank"`
	Snippet      string          `json:"snippet"`
	Details      json.RawMessage `json:"details"`
}

func (cc *CreditCardKBController) runFTS(ctx context.Context, matchExpr string, limit int) ([]creditCardSearchItem, error) {
	rows, err := cc.db.QueryContext(ctx, `
		SELECT kb.card_id, kb.card_name, kb.card_name_norm, kb.aliases,
		       bm25(credit_card_kb_fts) AS rank,
		       snippet(credit_card_kb_fts, -1, '', '', '...', 24) AS snip,
		       kb.payload
		FROM credit_card_kb_fts
		JOIN credit_card_kb kb ON kb.card_id = credit_card_kb_fts.card_id
		WHERE credit_card_kb_fts MATCH ?
		ORDER BY rank ASC
		LIMIT ?`, matchExpr, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]creditCardSearchItem, 0)
	for rows.Next() {
		var item creditCardSearchItem
		var payload string
		if err := rows.Scan(&item.CardID, &item.CardName, &item.CardNameNorm, &item.Aliases, &item.BM25Rank, &item.Snippet, &payload); err != nil {
			return nil, err
		}
		item.Details = json.RawMessage(payload)
		out = append(out, item)
	}
	return out, rows.Err()
}
