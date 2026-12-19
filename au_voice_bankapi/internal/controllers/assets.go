package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"bank-backend/internal/models"
)

type AssetsController struct {
	db *sql.DB
}

func NewAssetsController(db *sql.DB) *AssetsController {
	return &AssetsController{db: db}
}

func (ac *AssetsController) ensureDB(w http.ResponseWriter) bool {
	if ac.db == nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "assets kb database is not available",
		})
		return false
	}
	return true
}

func (ac *AssetsController) GetProduct(w http.ResponseWriter, r *http.Request) {
	if !ac.ensureDB(w) {
		return
	}
	productID := strings.TrimSpace(r.PathValue("id"))
	res, status, err := ac.GetLoanProduct(r.Context(), productID)
	if err != nil {
		models.WriteJSON(w, status, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: res})
}

func (ac *AssetsController) FilterProducts(w http.ResponseWriter, r *http.Request) {
	if !ac.ensureDB(w) {
		return
	}
	q := r.URL.Query()
	var filter models.AssetFilterParams
	filter.Category = strings.ToLower(strings.TrimSpace(q.Get("category")))
	filter.CollateralRequired = strings.ToLower(strings.TrimSpace(q.Get("collateral_required")))

	if filter.CollateralRequired != "" &&
		filter.CollateralRequired != "yes" &&
		filter.CollateralRequired != "no" &&
		filter.CollateralRequired != "conditional" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "collateral_required must be yes, no, or conditional",
		})
		return
	}

	var err error
	if filter.NoCreditHistoryOK, err = parseOptionalBool(q.Get("no_credit_history_ok"), "no_credit_history_ok"); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	if filter.NoIncomeProofOnly, err = parseOptionalBool(q.Get("no_income_proof_only"), "no_income_proof_only"); err != nil {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	if rawMin := strings.TrimSpace(q.Get("min_amount_lte")); rawMin != "" {
		v, err := strconv.ParseFloat(rawMin, 64)
		if err != nil || v < 0 {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "min_amount_lte must be a non-negative number"})
			return
		}
		filter.MinAmountLTE = &v
	}
	if rawAge := strings.TrimSpace(q.Get("age")); rawAge != "" {
		v, err := strconv.Atoi(rawAge)
		if err != nil || v <= 0 {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "age must be a positive integer"})
			return
		}
		filter.Age = &v
	}

	res, status, err := ac.FilterLoanProducts(r.Context(), filter)
	if err != nil {
		models.WriteJSON(w, status, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: res})
}

func (ac *AssetsController) Search(w http.ResponseWriter, r *http.Request) {
	if !ac.ensureDB(w) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "q query parameter is required"})
		return
	}
	limit := parseLimitParam(r, 3, 9)

	results, status, err := ac.SearchLoanKB(r.Context(), q, limit)
	if err != nil {
		models.WriteJSON(w, status, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: results})
}

// GetLoanProduct resolves a parent loan product ID or a child sub-product ID.
func (ac *AssetsController) GetLoanProduct(ctx context.Context, productID string) (*models.AssetProductResult, int, error) {
	if productID == "" {
		return nil, http.StatusBadRequest, fmt.Errorf("product_id is required")
	}

	var payload string
	err := ac.db.QueryRowContext(ctx, `SELECT payload FROM loan_products WHERE id = ?`, productID).Scan(&payload)
	if err == nil {
		return &models.AssetProductResult{Product: json.RawMessage(payload)}, http.StatusOK, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, http.StatusInternalServerError, err
	}

	var parentID string
	err = ac.db.QueryRowContext(ctx, `
		SELECT lp.id, lp.payload
		FROM loan_sub_products sp
		JOIN loan_products lp ON lp.id = sp.parent_id
		WHERE sp.sub_id = ?`, productID,
	).Scan(&parentID, &payload)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, http.StatusNotFound, fmt.Errorf("loan product %q not found", productID)
	}
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}

	matchedSub := extractJSONArrayItemByID(payload, "sub_products", productID)
	return &models.AssetProductResult{
		Product:           json.RawMessage(payload),
		MatchedSubProduct: matchedSub,
	}, http.StatusOK, nil
}

// FilterLoanProducts queries indexed virtual generated columns and returns compact projections when >2 match.
func (ac *AssetsController) FilterLoanProducts(ctx context.Context, filter models.AssetFilterParams) (*models.AssetFilterResult, int, error) {
	query := `SELECT payload FROM loan_products WHERE 1=1`
	var args []any

	if filter.Category != "" {
		query += ` AND category = ?`
		args = append(args, filter.Category)
	}
	switch filter.CollateralRequired {
	case "no":
		query += ` AND collateral_required IN ('no', 'conditional')`
	case "yes", "conditional":
		query += ` AND collateral_required = ?`
		args = append(args, filter.CollateralRequired)
	}
	if filter.NoCreditHistoryOK != nil {
		if *filter.NoCreditHistoryOK {
			query += ` AND no_credit_history_ok = 1`
		} else {
			query += ` AND COALESCE(no_credit_history_ok, 0) = 0`
		}
	}
	if filter.NoIncomeProofOnly != nil {
		if *filter.NoIncomeProofOnly {
			query += ` AND no_income_proof_max_inr IS NOT NULL AND no_income_proof_max_inr > 0`
		} else {
			query += ` AND no_income_proof_max_inr IS NULL`
		}
	}
	if filter.MinAmountLTE != nil {
		query += ` AND (min_amount_inr IS NULL OR min_amount_inr <= ?)`
		args = append(args, *filter.MinAmountLTE)
	}
	if filter.Age != nil {
		query += ` AND (min_age_years IS NULL OR min_age_years <= ?) AND (max_age_years IS NULL OR max_age_years >= ?)`
		args = append(args, *filter.Age, *filter.Age)
	}
	query += ` ORDER BY rowid ASC`

	rows, err := ac.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	defer rows.Close()

	var payloads []json.RawMessage
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, http.StatusInternalServerError, err
		}
		payloads = append(payloads, json.RawMessage(p))
	}
	if err := rows.Err(); err != nil {
		return nil, http.StatusInternalServerError, err
	}

	if len(payloads) <= 2 {
		if payloads == nil {
			payloads = []json.RawMessage{}
		}
		return &models.AssetFilterResult{
			Mode:  "full",
			Count: len(payloads),
			Items: payloads,
		}, http.StatusOK, nil
	}

	compact := make([]models.AssetProductCompact, 0, len(payloads))
	for _, raw := range payloads {
		compact = append(compact, projectCompactAsset(raw))
	}
	return &models.AssetFilterResult{
		Mode:  "compact",
		Count: len(compact),
		Items: compact,
	}, http.StatusOK, nil
}

// SearchLoanKB performs sanitized FTS5 bm25 search (AND with OR fallback) and deduplicates overlapping vehicle loan portfolios.
func (ac *AssetsController) SearchLoanKB(ctx context.Context, rawQuery string, limit int) ([]models.AssetSearchResult, int, error) {
	if limit <= 0 {
		limit = 3
	}
	tokens := extractAssetSearchTokens(rawQuery)
	if len(tokens) == 0 {
		return nil, http.StatusBadRequest, fmt.Errorf("q must contain alphanumeric characters")
	}

	fetchLimit := limit + 2
	andExpr := strings.Join(tokens, " ")
	results, err := ac.runAssetFTSQuery(ctx, andExpr, fetchLimit)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	if len(results) == 0 && len(tokens) > 1 {
		orExpr := strings.Join(tokens, " OR ")
		results, err = ac.runAssetFTSQuery(ctx, orExpr, fetchLimit)
		if err != nil {
			return nil, http.StatusInternalServerError, err
		}
	}

	deduped := deduplicateVehicleResults(rawQuery, results)
	if len(deduped) > limit {
		deduped = deduped[:limit]
	}
	return deduped, http.StatusOK, nil
}

func (ac *AssetsController) runAssetFTSQuery(ctx context.Context, matchExpr string, limit int) ([]models.AssetSearchResult, error) {
	rows, err := ac.db.QueryContext(ctx, `
		SELECT lp.id, lp.name, bm25(loan_products_fts) AS rank, lp.payload
		FROM loan_products_fts
		JOIN loan_products lp ON lp.id = loan_products_fts.id
		WHERE loan_products_fts MATCH ?
		ORDER BY rank ASC
		LIMIT ?`, matchExpr, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]models.AssetSearchResult, 0)
	for rows.Next() {
		var r models.AssetSearchResult
		var payload string
		if err := rows.Scan(&r.ID, &r.Name, &r.Rank, &payload); err != nil {
			return nil, err
		}
		r.Payload = json.RawMessage(payload)
		out = append(out, r)
	}
	return out, rows.Err()
}

func deduplicateVehicleResults(rawQuery string, results []models.AssetSearchResult) []models.AssetSearchResult {
	qLower := strings.ToLower(rawQuery)
	keepBoth := strings.Contains(qLower, "student") ||
		strings.Contains(qLower, "pre-approved") ||
		strings.Contains(qLower, "preapproved") ||
		strings.Contains(qLower, "pre approved") ||
		strings.Contains(qLower, "business")
	if keepBoth {
		return results
	}

	hasVehicle := false
	hasBusinessVehicle := false
	for _, r := range results {
		if r.ID == "au_vehicle_loan" {
			hasVehicle = true
		} else if r.ID == "au_business_vehicle_loan" {
			hasBusinessVehicle = true
		}
	}
	if !(hasVehicle && hasBusinessVehicle) {
		return results
	}

	out := make([]models.AssetSearchResult, 0, len(results)-1)
	for _, r := range results {
		if r.ID == "au_business_vehicle_loan" {
			continue
		}
		out = append(out, r)
	}
	return out
}

func projectCompactAsset(raw json.RawMessage) models.AssetProductCompact {
	var full struct {
		ID          string                      `json:"id"`
		Name        string                      `json:"name"`
		Category    string                      `json:"category"`
		Overview    string                      `json:"overview"`
		Collateral  json.RawMessage             `json:"collateral"`
		LoanTerms   json.RawMessage             `json:"loan_terms"`
		SubProducts []models.AssetSubProductRef `json:"sub_products"`
	}
	_ = json.Unmarshal(raw, &full)
	if full.SubProducts == nil {
		full.SubProducts = []models.AssetSubProductRef{}
	}
	return models.AssetProductCompact{
		ID:          full.ID,
		Name:        full.Name,
		Category:    full.Category,
		Overview:    full.Overview,
		Collateral:  full.Collateral,
		LoanTerms:   full.LoanTerms,
		SubProducts: full.SubProducts,
	}
}

func extractAssetSearchTokens(raw string) []string {
	var tokens []string
	var cur strings.Builder
	for _, r := range strings.ToLower(raw) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tok := cur.String()
			if tok != "and" && tok != "or" && tok != "not" && tok != "near" {
				tokens = append(tokens, tok)
			}
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tok := cur.String()
		if tok != "and" && tok != "or" && tok != "not" && tok != "near" {
			tokens = append(tokens, tok)
		}
	}
	return tokens
}

func parseOptionalBool(raw, name string) (*bool, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return nil, nil
	}
	if v == "true" || v == "1" {
		b := true
		return &b, nil
	}
	if v == "false" || v == "0" {
		b := false
		return &b, nil
	}
	return nil, fmt.Errorf("%s must be true or false", name)
}
