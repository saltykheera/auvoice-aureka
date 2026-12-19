package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"bank-backend/internal/models"
)

const amcCompletenessNotice = "AU Mutual Funds offers schemes from 38 AMCs total (is_complete_list=false); only 28 are explicitly listed. Do not claim an unlisted AMC is unavailable."

type WealthController struct {
	db *sql.DB
}

func NewWealthController(db *sql.DB) *WealthController {
	return &WealthController{db: db}
}

func (wc *WealthController) ensureDB(w http.ResponseWriter) bool {
	if wc.db == nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "wealth kb database is not available",
		})
		return false
	}
	return true
}

func (wc *WealthController) GetProduct(w http.ResponseWriter, r *http.Request) {
	if !wc.ensureDB(w) {
		return
	}
	productID := strings.TrimSpace(r.PathValue("id"))
	res, status, err := wc.GetWealthOrInsuranceProduct(r.Context(), productID)
	if err != nil {
		models.WriteJSON(w, status, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: res})
}

func (wc *WealthController) Search(w http.ResponseWriter, r *http.Request) {
	if !wc.ensureDB(w) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "q query parameter is required"})
		return
	}
	limit := parseLimitParam(r, 2, 4)

	results, status, err := wc.SearchWealthAndInsuranceKB(r.Context(), q, limit)
	if err != nil {
		models.WriteJSON(w, status, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: results})
}

// GetWealthOrInsuranceProduct resolves a parent product ID or a child sub_plan ID.
func (wc *WealthController) GetWealthOrInsuranceProduct(ctx context.Context, productID string) (*models.WealthProductResult, int, error) {
	if productID == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("product_id is required")
	}

	var payload string
	err := wc.db.QueryRowContext(ctx, `SELECT payload FROM wealth_insurance_products WHERE id = ?`, productID).Scan(&payload)
	if err == nil {
		res := &models.WealthProductResult{Product: json.RawMessage(payload)}
		if productID == "au_mutual_funds" {
			res.AMCNotice = amcCompletenessNotice
		}
		return res, http.StatusOK, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, http.StatusInternalServerError, err
	}

	err = wc.db.QueryRowContext(ctx, `
		SELECT wp.payload
		FROM wealth_insurance_sub_plans sp
		JOIN wealth_insurance_products wp ON wp.id = sp.parent_id
		WHERE sp.sub_id = ?`, productID,
	).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, http.StatusNotFound, fmt.Errorf("wealth or insurance product %q not found", productID)
	}
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	return &models.WealthProductResult{
		Product:        json.RawMessage(payload),
		MatchedSubPlan: extractJSONArrayItemByID(payload, "sub_plans", productID),
	}, http.StatusOK, nil
}

// SearchWealthAndInsuranceKB runs sanitized FTS5 bm25 search (AND with OR fallback) and preserves AMC completeness guardrails.
func (wc *WealthController) SearchWealthAndInsuranceKB(ctx context.Context, rawQuery string, limit int) ([]models.WealthSearchResult, int, error) {
	if limit <= 0 {
		limit = 2
	}
	tokens := extractAssetSearchTokens(rawQuery)
	if len(tokens) == 0 {
		return nil, http.StatusBadRequest, fmt.Errorf("q must contain alphanumeric characters")
	}

	andExpr := strings.Join(tokens, " ")
	results, err := wc.runWealthFTSQuery(ctx, andExpr, limit)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	if len(results) == 0 && len(tokens) > 1 {
		orExpr := strings.Join(tokens, " OR ")
		results, err = wc.runWealthFTSQuery(ctx, orExpr, limit)
		if err != nil {
			return nil, http.StatusInternalServerError, err
		}
	}
	return results, http.StatusOK, nil
}

func (wc *WealthController) runWealthFTSQuery(ctx context.Context, matchExpr string, limit int) ([]models.WealthSearchResult, error) {
	rows, err := wc.db.QueryContext(ctx, `
		SELECT wp.id, wp.name, bm25(wealth_insurance_fts) AS rank, wp.payload
		FROM wealth_insurance_fts
		JOIN wealth_insurance_products wp ON wp.id = wealth_insurance_fts.id
		WHERE wealth_insurance_fts MATCH ?
		ORDER BY rank ASC
		LIMIT ?`, matchExpr, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.WealthSearchResult, 0)
	for rows.Next() {
		var r models.WealthSearchResult
		var payload string
		if err := rows.Scan(&r.ID, &r.Name, &r.Rank, &payload); err != nil {
			return nil, err
		}
		r.Payload = json.RawMessage(payload)
		if r.ID == "au_mutual_funds" {
			r.AMCNotice = amcCompletenessNotice
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func extractJSONArrayItemByID(parentPayload, arrayKey, itemID string) json.RawMessage {
	var m map[string][]json.RawMessage
	if err := json.Unmarshal([]byte(parentPayload), &m); err != nil {
		return nil
	}
	for _, raw := range m[arrayKey] {
		var item struct {
			ID string `json:"id"`
		}
		if err := json.Unmarshal(raw, &item); err == nil && item.ID == itemID {
			return raw
		}
	}
	return nil
}
