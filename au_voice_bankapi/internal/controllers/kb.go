package controllers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bank-backend/internal/models"
)

type KBController struct {
	db *sql.DB
}

func NewKBController(db *sql.DB) *KBController {
	return &KBController{db: db}
}

func (k *KBController) ensureDB(w http.ResponseWriter) bool {
	if k.db == nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "kb database is not available",
		})
		return false
	}
	return true
}

func (k *KBController) ListProducts(w http.ResponseWriter, r *http.Request) {
	if !k.ensureDB(w) {
		return
	}
	q := r.URL.Query()
	cat := normalizeKBCategory(q.Get("category"))
	if q.Get("category") != "" && cat == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "category must be savings_account, current_account, or term_deposit",
		})
		return
	}

	summaryOnly := strings.EqualFold(strings.TrimSpace(q.Get("summary")), "true")
	cols := `id, category, name, target_segment, onboarding_status, zero_balance, balance_metric,
	         min_balance_inr, max_rate_pct, has_lounge, has_cashback, locker_discount_pct, has_rm, summary_text`
	if !summaryOnly {
		cols += `, raw_json`
	}

	query := `SELECT ` + cols + ` FROM kb_products WHERE 1=1`
	var args []any

	if cat != "" {
		query += ` AND category = ?`
		args = append(args, cat)
	}
	if status := strings.TrimSpace(q.Get("status")); status != "" {
		query += ` AND LOWER(onboarding_status) = LOWER(?)`
		args = append(args, status)
	}
	if seg := strings.TrimSpace(q.Get("segment")); seg != "" {
		query += ` AND LOWER(target_segment) LIKE '%' || LOWER(?) || '%'`
		args = append(args, seg)
	}

	for param, col := range map[string]string{
		"zero_balance": "zero_balance",
		"lounge":       "has_lounge",
		"cashback":     "has_cashback",
		"rm":           "has_rm",
	} {
		val := strings.ToLower(strings.TrimSpace(q.Get(param)))
		if val == "true" || val == "1" {
			query += ` AND ` + col + ` = 1`
		} else if val == "false" || val == "0" {
			query += ` AND ` + col + ` = 0`
		} else if val != "" {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: param + " must be true or false"})
			return
		}
	}

	if ld := strings.ToLower(strings.TrimSpace(q.Get("locker_discount"))); ld == "true" || ld == "1" {
		query += ` AND locker_discount_pct IS NOT NULL AND locker_discount_pct > 0`
	}
	if maxAMBStr := strings.TrimSpace(q.Get("max_amb")); maxAMBStr != "" {
		maxAMB, err := strconv.ParseInt(maxAMBStr, 10, 64)
		if err != nil || maxAMB < 0 {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "max_amb must be a non-negative integer"})
			return
		}
		query += ` AND (zero_balance = 1 OR (min_balance_inr IS NOT NULL AND min_balance_inr <= ?))`
		args = append(args, maxAMB)
	}

	query += ` ORDER BY category ASC, COALESCE(min_balance_inr, 0) ASC, name ASC`

	rows, err := k.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	if summaryOnly {
		out := make([]models.KBProductSummary, 0)
		for rows.Next() {
			s, err := scanKBSummary(rows)
			if err != nil {
				models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
				return
			}
			out = append(out, s)
		}
		if err := rows.Err(); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
		return
	}

	out := make([]json.RawMessage, 0)
	for rows.Next() {
		var s models.KBProductSummary
		var zero, lounge, cash, rm int
		var minBal sql.NullInt64
		var maxRate sql.NullFloat64
		var lockDisc sql.NullInt64
		var rawJSON string
		if err := rows.Scan(
			&s.ID, &s.Category, &s.Name, &s.TargetSegment, &s.OnboardingStatus,
			&zero, &s.BalanceMetric, &minBal, &maxRate, &lounge, &cash, &lockDisc, &rm,
			&s.SummaryText, &rawJSON,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		out = append(out, json.RawMessage(rawJSON))
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (k *KBController) GetProduct(w http.ResponseWriter, r *http.Request) {
	if !k.ensureDB(w) {
		return
	}
	ref := strings.TrimSpace(r.PathValue("id"))
	if ref == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "product id is required"})
		return
	}

	var id, name, category, rawJSON string
	err := k.db.QueryRowContext(r.Context(), `
		SELECT id, name, category, raw_json
		FROM kb_products
		WHERE id = ? OR LOWER(name) = LOWER(?)
		LIMIT 1`, ref, ref,
	).Scan(&id, &name, &category, &rawJSON)
	if errors.Is(err, sql.ErrNoRows) {
		models.WriteJSON(w, http.StatusNotFound, models.APIResponse{Success: false, Error: "kb product not found"})
		return
	}
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	flags, err := k.fetchFlags(r.Context(), id, "")
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	section := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("section")))
	if section != "" && section != "all" {
		sliced, ok := sliceProductSection(rawJSON, section)
		if !ok {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
				Success: false,
				Error:   "unknown section; valid sections: balance, interest, debit_card, lounge, locker, cashback, fees, limits, insurance, family, eligibility, documents, benefits, exclusions, conditions, ideal, faqs, status",
			})
			return
		}
		models.WriteJSON(w, http.StatusOK, models.APIResponse{
			Success: true,
			Data: map[string]any{
				"id":       id,
				"name":     name,
				"category": category,
				"section":  section,
				"data":     sliced,
				"flags":    flags,
			},
		})
		return
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: models.KBProductDetail{
			Product: json.RawMessage(rawJSON),
			Flags:   flags,
		},
	})
}

func (k *KBController) Search(w http.ResponseWriter, r *http.Request) {
	if !k.ensureDB(w) {
		return
	}
	rawQ := strings.TrimSpace(r.URL.Query().Get("q"))
	if rawQ == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "q query parameter is required"})
		return
	}
	ftsExpr := buildFTSPrefixQuery(rawQ)
	if ftsExpr == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "q must contain alphanumeric characters"})
		return
	}

	cat := normalizeKBCategory(r.URL.Query().Get("category"))
	if r.URL.Query().Get("category") != "" && cat == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "invalid category"})
		return
	}
	limit := parseLimitParam(r, 10, 35)

	query := `
		SELECT p.id, p.category, p.name, p.target_segment, p.onboarding_status, p.summary_text,
		       snippet(kb_search_fts, -1, '', '', '...', 24) AS snip
		FROM kb_search_fts
		JOIN kb_products p ON p.id = kb_search_fts.id
		WHERE kb_search_fts MATCH ?`
	args := []any{ftsExpr}
	if cat != "" {
		query += ` AND p.category = ?`
		args = append(args, cat)
	}
	query += ` ORDER BY rank LIMIT ?`
	args = append(args, limit)

	rows, err := k.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	hits := make([]models.KBSearchHit, 0)
	for rows.Next() {
		var h models.KBSearchHit
		if err := rows.Scan(&h.ID, &h.Category, &h.Name, &h.TargetSegment, &h.OnboardingStatus, &h.SummaryText, &h.Snippet); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		hits = append(hits, h)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: hits})
}

func (k *KBController) Compare(w http.ResponseWriter, r *http.Request) {
	if !k.ensureDB(w) {
		return
	}
	rawIDs := strings.TrimSpace(r.URL.Query().Get("ids"))
	if rawIDs == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "ids query parameter is required (comma-separated, 2-5 product IDs)"})
		return
	}

	var ids []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(rawIDs, ",") {
		id := strings.TrimSpace(part)
		if id != "" && !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 || len(ids) > 5 {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "provide between 2 and 5 unique product IDs"})
		return
	}

	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}

	rows, err := k.db.QueryContext(r.Context(), `SELECT id, raw_json FROM kb_products WHERE id IN (`+placeholders+`)`, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	byID := make(map[string]map[string]any, len(ids))
	for rows.Next() {
		var id, rawJSON string
		if err := rows.Scan(&id, &rawJSON); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		var full map[string]any
		_ = json.Unmarshal([]byte(rawJSON), &full)
		byID[id] = buildCompareSnapshot(full)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	ordered := make([]map[string]any, 0, len(ids))
	var missing []string
	for _, id := range ids {
		if snap, ok := byID[id]; ok {
			ordered = append(ordered, snap)
		} else {
			missing = append(missing, id)
		}
	}
	if len(missing) > 0 {
		models.WriteJSON(w, http.StatusNotFound, models.APIResponse{
			Success: false,
			Error:   "unknown product id(s): " + strings.Join(missing, ", "),
		})
		return
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: ordered})
}

func (k *KBController) CategoryOverview(w http.ResponseWriter, r *http.Request) {
	if !k.ensureDB(w) {
		return
	}
	cat := normalizeKBCategory(r.PathValue("category"))
	if cat == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{
			Success: false,
			Error:   "category must be savings_account, current_account, or term_deposit",
		})
		return
	}

	var metaKey string
	switch cat {
	case "term_deposit":
		metaKey = "term_deposits_meta"
	case "current_account":
		metaKey = "current_accounts_meta"
	default:
		metaKey = "metadata"
	}

	var metaJSON string
	if err := k.db.QueryRowContext(r.Context(), `SELECT value_json FROM kb_metadata WHERE key = ?`, metaKey).Scan(&metaJSON); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	rows, err := k.db.QueryContext(r.Context(), `
		SELECT id, category, name, target_segment, onboarding_status, zero_balance, balance_metric,
		       min_balance_inr, max_rate_pct, has_lounge, has_cashback, locker_discount_pct, has_rm, summary_text
		FROM kb_products WHERE category = ?
		ORDER BY COALESCE(min_balance_inr, 0) ASC, name ASC`, cat,
	)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	products := make([]models.KBProductSummary, 0)
	for rows.Next() {
		s, err := scanKBSummary(rows)
		if err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		products = append(products, s)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]any{
			"category": cat,
			"overview": json.RawMessage(metaJSON),
			"products": products,
		},
	})
}

func (k *KBController) Flags(w http.ResponseWriter, r *http.Request) {
	if !k.ensureDB(w) {
		return
	}
	prodID := strings.TrimSpace(r.URL.Query().Get("product_id"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))

	flags, err := k.fetchFlags(r.Context(), prodID, status)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	var metaRaw, missingRaw string
	_ = k.db.QueryRowContext(r.Context(), `SELECT value_json FROM kb_metadata WHERE key = 'metadata'`).Scan(&metaRaw)
	_ = k.db.QueryRowContext(r.Context(), `SELECT value_json FROM kb_metadata WHERE key = 'referenced_missing_products'`).Scan(&missingRaw)
	if metaRaw == "" {
		metaRaw = "{}"
	}
	if missingRaw == "" {
		missingRaw = "[]"
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]any{
			"metadata":                    json.RawMessage(metaRaw),
			"data_quality_flags":          flags,
			"referenced_missing_products": json.RawMessage(missingRaw),
		},
	})
}

func (k *KBController) fetchFlags(ctx context.Context, productID, status string) ([]models.KBDataQualityFlag, error) {
	query := `SELECT id, severity, status, product_id, issue, resolution_applied FROM kb_data_quality_flags WHERE 1=1`
	var args []any
	if productID != "" {
		query += ` AND product_id = ?`
		args = append(args, productID)
	}
	if status != "" {
		query += ` AND LOWER(status) = LOWER(?)`
		args = append(args, status)
	}
	query += ` ORDER BY id ASC`

	rows, err := k.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	flags := make([]models.KBDataQualityFlag, 0)
	for rows.Next() {
		var f models.KBDataQualityFlag
		var pid sql.NullString
		if err := rows.Scan(&f.ID, &f.Severity, &f.Status, &pid, &f.Issue, &f.ResolutionApplied); err != nil {
			return nil, err
		}
		if pid.Valid {
			val := pid.String
			f.ProductID = &val
		}
		flags = append(flags, f)
	}
	return flags, rows.Err()
}

func scanKBSummary(scanner interface{ Scan(...any) error }) (models.KBProductSummary, error) {
	var s models.KBProductSummary
	var zero, lounge, cash, rm int
	var minBal sql.NullInt64
	var maxRate sql.NullFloat64
	var lockDisc sql.NullInt64
	err := scanner.Scan(
		&s.ID, &s.Category, &s.Name, &s.TargetSegment, &s.OnboardingStatus,
		&zero, &s.BalanceMetric, &minBal, &maxRate, &lounge, &cash, &lockDisc, &rm,
		&s.SummaryText,
	)
	if err != nil {
		return s, err
	}
	s.ZeroBalance = zero == 1
	s.HasLounge = lounge == 1
	s.HasCashback = cash == 1
	s.HasRM = rm == 1
	s.MinBalanceINR = nullInt64Ptr(minBal)
	s.MaxRatePct = nullFloat64Ptr(maxRate)
	s.LockerDiscountPct = nullIntPtr(lockDisc)
	return s, nil
}

func normalizeKBCategory(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "savings", "savings_account", "savings_accounts", "sa":
		return "savings_account"
	case "current", "current_account", "current_accounts", "ca":
		return "current_account"
	case "td", "term_deposit", "term_deposits", "fd":
		return "term_deposit"
	default:
		return ""
	}
}

func sliceProductSection(rawJSON, section string) (any, bool) {
	var m map[string]any
	if err := json.Unmarshal([]byte(rawJSON), &m); err != nil {
		return nil, false
	}

	sectionKeys := map[string][]string{
		"balance":     {"balance_requirement", "min_deposit_amount", "min_deposit_currency"},
		"interest":    {"interest", "interest_rate_general_max_pct_pa", "interest_rate_senior_max_pct_pa", "senior_additional_rate_pct_pa", "tenure"},
		"debit_card":  {"debit_card"},
		"lounge":      {"lounge_access"},
		"locker":      {"locker_benefit"},
		"cashback":    {"cashback"},
		"fees":        {"fees_and_charges"},
		"limits":      {"transaction_limits"},
		"insurance":   {"insurance_benefits"},
		"family":      {"family_banking"},
		"eligibility": {"eligibility", "ideal_customer_profile", "best_suited_for"},
		"documents":   {"documents_required", "application_channels"},
		"benefits":    {"key_benefits", "additional_benefits", "key_features", "key_benefit_summary"},
		"exclusions":  {"exclusions"},
		"conditions":  {"notable_conditions", "status_note"},
		"ideal":       {"ideal_customer_profile", "best_suited_for"},
		"faqs":        {"faqs"},
		"status":      {"onboarding_status", "status_note"},
		"tax":         {"tax_treatment"},
		"nri":         {"nre_vs_nro", "supported_currencies"},
	}

	keys, ok := sectionKeys[section]
	if !ok {
		return nil, false
	}
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		if val, exists := m[k]; exists && val != nil {
			out[k] = val
		}
	}
	return out, true
}

func buildCompareSnapshot(m map[string]any) map[string]any {
	keys := []string{
		"id", "name", "category", "target_segment", "onboarding_status", "status_note",
		"balance_requirement", "interest", "debit_card", "lounge_access", "locker_benefit",
		"cashback", "relationship_manager", "fees_and_charges", "key_benefits",
		"interest_rate_general_max_pct_pa", "interest_rate_senior_max_pct_pa",
		"min_deposit_amount", "tenure", "key_features", "best_suited_for",
	}
	out := make(map[string]any)
	for _, k := range keys {
		if v, exists := m[k]; exists && v != nil {
			out[k] = v
		}
	}
	return out
}
