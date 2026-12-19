package controllers

import (
	"database/sql"
	"net/http"
	"strconv"
	"strings"
	"unicode"

	"bank-backend/internal/models"
)

type RatesController struct {
	db *sql.DB
}

func NewRatesController(db *sql.DB) *RatesController {
	return &RatesController{db: db}
}

func (rc *RatesController) ensureDB(w http.ResponseWriter) bool {
	if rc.db == nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "rates database is not available",
		})
		return false
	}
	return true
}

func (rc *RatesController) Meta(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	var doc models.RateDocument
	var disc sql.NullString
	err := rc.db.QueryRowContext(r.Context(), `
		SELECT doc_id, doc_code, title, bank_name, effective_from, disclaimer
		FROM documents WHERE is_active = 1 ORDER BY doc_id DESC LIMIT 1`,
	).Scan(&doc.DocID, &doc.DocCode, &doc.Title, &doc.BankName, &doc.EffectiveFrom, &disc)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	doc.Disclaimer = disc.String
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: doc})
}

func (rc *RatesController) Search(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	rawQ := strings.TrimSpace(r.URL.Query().Get("q"))
	if rawQ == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "q query parameter is required"})
		return
	}
	entityType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
	limit := parseLimitParam(r, 10, 50)

	ftsExpr := buildFTSPrefixQuery(rawQ)
	if ftsExpr == "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "q must contain alphanumeric characters"})
		return
	}

	query := `
		SELECT entity_type, entity_id, canonical_name
		FROM product_search_fts
		WHERE product_search_fts MATCH ?`
	args := []any{ftsExpr}
	if entityType != "" {
		query += ` AND entity_type = ?`
		args = append(args, entityType)
	}
	query += ` ORDER BY rank LIMIT ?`
	args = append(args, limit)

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	hits := make([]models.ProductSearchHit, 0)
	for rows.Next() {
		var hit models.ProductSearchHit
		if err := rows.Scan(&hit.EntityType, &hit.EntityID, &hit.CanonicalName); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		hits = append(hits, hit)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: hits})
}

func (rc *RatesController) SavingsVariants(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	residency := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("residency")))
	category := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("category")))
	variant := strings.TrimSpace(r.URL.Query().Get("variant"))

	query := `
		SELECT d.effective_from, sv.residency, sv.account_category, sv.variant_name,
		       sv.urban_min_balance, sv.core_min_balance, sv.balance_metric, sv.source_page
		FROM savings_variants sv
		JOIN documents d ON d.doc_id = sv.doc_id AND d.is_active = 1
		WHERE 1=1`
	var args []any
	if residency != "" {
		query += ` AND sv.residency = ?`
		args = append(args, residency)
	}
	if category != "" {
		query += ` AND sv.account_category = ?`
		args = append(args, category)
	}
	if variant != "" {
		query += ` AND LOWER(sv.variant_name) LIKE '%' || LOWER(?) || '%'`
		args = append(args, variant)
	}
	query += ` ORDER BY sv.id ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.SavingsVariantRate, 0)
	for rows.Next() {
		var item models.SavingsVariantRate
		var urban, core sql.NullInt64
		if err := rows.Scan(
			&item.EffectiveFrom, &item.Residency, &item.AccountCategory, &item.VariantName,
			&urban, &core, &item.BalanceMetric, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		item.UrbanMinBalance = nullIntPtr(urban)
		item.CoreMinBalance = nullIntPtr(core)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) SavingsInterest(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	residency := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("residency")))
	if residency == "" {
		residency = "DOMESTIC"
	}

	balStr := strings.TrimSpace(r.URL.Query().Get("balance"))
	var hasBalance bool
	var balanceINR int64
	if balStr != "" {
		v, err := strconv.ParseInt(balStr, 10, 64)
		if err != nil || v < 0 {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "balance must be a non-negative integer INR amount"})
			return
		}
		hasBalance = true
		balanceINR = v
	}

	rows, err := rc.db.QueryContext(r.Context(), `
		SELECT d.effective_from, s.residency, s.slab_code, s.slab_label,
		       s.min_balance_inr, s.max_balance_inr, s.rate_pct, COALESCE(s.special_note, ''), s.source_page
		FROM savings_interest_slabs s
		JOIN documents d ON d.doc_id = s.doc_id AND d.is_active = 1
		WHERE s.residency = ?
		ORDER BY s.min_balance_inr ASC`, residency,
	)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	slabs := make([]models.SavingsInterestSlab, 0)
	for rows.Next() {
		var s models.SavingsInterestSlab
		var maxBal sql.NullInt64
		var rate sql.NullFloat64
		if err := rows.Scan(
			&s.EffectiveFrom, &s.Residency, &s.SlabCode, &s.SlabLabel,
			&s.MinBalanceINR, &maxBal, &rate, &s.SpecialNote, &s.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		s.MaxBalanceINR = nullInt64Ptr(maxBal)
		s.RatePct = nullFloat64Ptr(rate)
		slabs = append(slabs, s)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}

	if !hasBalance {
		models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: slabs})
		return
	}

	calc := calculateIncrementalSavingsInterest(residency, balanceINR, slabs)
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: calc})
}

func (rc *RatesController) FDRates(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	residency := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("residency")))
	custType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("customer_type")))
	callableStr := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("callable")))
	overview := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("overview")), "true")

	days, ok := parseTenureDays(r)
	if !ok {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "days, months, and years must be positive integers"})
		return
	}

	if overview {
		rc.fdOverview(w, r, residency, days)
		return
	}

	query := `
		SELECT effective_from, residency, deposit_type, is_callable, customer_type,
		       min_amount_inr, max_amount_inr, tenure_label, min_days, max_days, rate_pct, source_page
		FROM v_term_deposits_fd_active
		WHERE 1=1`
	var args []any
	if residency != "" {
		query += ` AND residency = ?`
		args = append(args, residency)
	}
	if custType != "" {
		query += ` AND customer_type = ?`
		args = append(args, custType)
	}
	if callableStr == "true" || callableStr == "1" {
		query += ` AND is_callable = 1`
	} else if callableStr == "false" || callableStr == "0" {
		query += ` AND is_callable = 0`
	} else if callableStr != "" {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "callable must be true or false"})
		return
	}
	if days > 0 {
		query += ` AND min_days <= ? AND ? <= max_days`
		args = append(args, days, days)
	}
	query += ` ORDER BY residency ASC, is_callable DESC, customer_type ASC, min_days ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.FDRate, 0)
	for rows.Next() {
		var item models.FDRate
		var isCall int
		if err := rows.Scan(
			&item.EffectiveFrom, &item.Residency, &item.DepositType, &isCall, &item.CustomerType,
			&item.MinAmountINR, &item.MaxAmountINR, &item.TenureLabel, &item.MinDays, &item.MaxDays,
			&item.RatePct, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		item.IsCallable = isCall == 1
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) fdOverview(w http.ResponseWriter, r *http.Request, residency string, days int) {
	query := `
		SELECT effective_from, residency, tenure_label, min_days, max_days,
		       callable_regular, callable_senior_citizen, non_callable_regular, source_page
		FROM v_term_deposits_fd_overview
		WHERE 1=1`
	var args []any
	if residency != "" {
		query += ` AND residency = ?`
		args = append(args, residency)
	}
	if days > 0 {
		query += ` AND min_days <= ? AND ? <= max_days`
		args = append(args, days, days)
	}

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.FDOverview, 0)
	for rows.Next() {
		var item models.FDOverview
		if err := rows.Scan(
			&item.EffectiveFrom, &item.Residency, &item.TenureLabel, &item.MinDays, &item.MaxDays,
			&item.CallableRegular, &item.CallableSeniorCitizen, &item.NonCallableRegular, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) FCNRRates(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	currency := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("currency")))
	amountBand := strings.TrimSpace(r.URL.Query().Get("amount_band"))
	overview := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("overview")), "true")

	if overview {
		query := `SELECT effective_from, currency_band, COALESCE(yr_1_to_2, '-'), COALESCE(yr_2_to_3, '-'), COALESCE(yr_3_to_4, '-'), COALESCE(yr_4_to_5, '-'), COALESCE(yr_5_max, '-'), source_page FROM v_term_deposits_fcnr_overview WHERE 1=1`
		var args []any
		if currency != "" {
			query += ` AND currency_band LIKE ? || '%'`
			args = append(args, currency)
		}
		rows, err := rc.db.QueryContext(r.Context(), query, args...)
		if err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		defer rows.Close()
		out := make([]models.FCNROverview, 0)
		for rows.Next() {
			var item models.FCNROverview
			if err := rows.Scan(&item.EffectiveFrom, &item.CurrencyBand, &item.Yr1To2, &item.Yr2To3, &item.Yr3To4, &item.Yr4To5, &item.Yr5Max, &item.SourcePage); err != nil {
				models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
				return
			}
			out = append(out, item)
		}
		if err := rows.Err(); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
		return
	}

	var years int
	if yStr := strings.TrimSpace(r.URL.Query().Get("years")); yStr != "" {
		v, err := strconv.Atoi(yStr)
		if err != nil || v <= 0 {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "years must be a positive integer"})
			return
		}
		years = v
	}

	query := `
		SELECT effective_from, currency, amount_band, tenure_label, min_years, max_years_excl, rate_pct, source_page
		FROM v_term_deposits_fcnr_active
		WHERE 1=1`
	var args []any
	if currency != "" {
		query += ` AND currency = ?`
		args = append(args, currency)
	}
	if amountBand != "" {
		query += ` AND amount_band = ?`
		args = append(args, amountBand)
	}
	if years > 0 {
		query += ` AND min_years <= ? AND (max_years_excl IS NULL OR ? < max_years_excl)`
		args = append(args, years, years)
	}
	query += ` ORDER BY currency ASC, amount_band ASC, min_years ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.FCNRRate, 0)
	for rows.Next() {
		var item models.FCNRRate
		var maxY sql.NullInt64
		if err := rows.Scan(
			&item.EffectiveFrom, &item.Currency, &item.AmountBand, &item.TenureLabel,
			&item.MinYears, &maxY, &item.RatePct, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		item.MaxYearsExcl = nullIntPtr(maxY)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) LoanRates(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	category := strings.TrimSpace(r.URL.Query().Get("category"))
	variant := strings.TrimSpace(r.URL.Query().Get("variant"))
	rateType := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("rate_type")))
	overview := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("overview")), "true")

	if overview {
		query := `
			SELECT effective_from, loan_category, sub_variant, rate_type, tenure_slabs, amount_range,
			       rate_of_interest, processing_charges, notes, source_page
			FROM v_loans_overview WHERE 1=1`
		var args []any
		if category != "" {
			query += ` AND LOWER(loan_category) LIKE '%' || LOWER(?) || '%'`
			args = append(args, category)
		}
		if variant != "" {
			query += ` AND (LOWER(sub_variant) LIKE '%' || LOWER(?) || '%' OR LOWER(loan_category) LIKE '%' || LOWER(?) || '%')`
			args = append(args, variant, variant)
		}
		if rateType != "" {
			query += ` AND UPPER(rate_type) = ?`
			args = append(args, rateType)
		}
		rows, err := rc.db.QueryContext(r.Context(), query, args...)
		if err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		defer rows.Close()

		out := make([]models.LoanOverview, 0)
		for rows.Next() {
			var item models.LoanOverview
			if err := rows.Scan(
				&item.EffectiveFrom, &item.LoanCategory, &item.SubVariant, &item.RateType,
				&item.TenureSlabs, &item.AmountRange, &item.RateOfInterest,
				&item.ProcessingCharges, &item.Notes, &item.SourcePage,
			); err != nil {
				models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
				return
			}
			out = append(out, item)
		}
		if err := rows.Err(); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
		return
	}

	query := `
		SELECT effective_from, id, loan_category, sub_variant, COALESCE(rate_type, ''),
		       COALESCE(tenure_slab, ''), COALESCE(amount_range_text, ''), max_rate_pct,
		       rate_display, processing_fee_text, COALESCE(notes, ''), source_page
		FROM v_loans_active WHERE 1=1`
	var args []any
	if category != "" {
		query += ` AND LOWER(loan_category) LIKE '%' || LOWER(?) || '%'`
		args = append(args, category)
	}
	if variant != "" {
		query += ` AND (LOWER(sub_variant) LIKE '%' || LOWER(?) || '%' OR LOWER(loan_category) LIKE '%' || LOWER(?) || '%')`
		args = append(args, variant, variant)
	}
	if rateType != "" {
		query += ` AND UPPER(COALESCE(rate_type, '')) = ?`
		args = append(args, rateType)
	}
	query += ` ORDER BY id ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.LoanRate, 0)
	for rows.Next() {
		var item models.LoanRate
		if err := rows.Scan(
			&item.EffectiveFrom, &item.ID, &item.LoanCategory, &item.SubVariant, &item.RateType,
			&item.TenureSlab, &item.AmountRangeText, &item.MaxRatePct,
			&item.RateDisplay, &item.ProcessingFeeText, &item.Notes, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) LockerCharges(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	size := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("size")))
	branchCat := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("branch_category")))
	branchTier := strings.TrimSpace(r.URL.Query().Get("branch_tier"))
	overview := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("overview")), "true")

	if overview {
		query := `SELECT effective_from, locker_size, cat_a_metro, cat_b_urban, cat_c_semi_urban, cat_d_rural, source_page FROM v_locker_charges_overview WHERE 1=1`
		var args []any
		if size != "" {
			query += ` AND locker_size = ?`
			args = append(args, size)
		}
		rows, err := rc.db.QueryContext(r.Context(), query, args...)
		if err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		defer rows.Close()
		out := make([]models.LockerOverview, 0)
		for rows.Next() {
			var item models.LockerOverview
			var a, b, c, d sql.NullInt64
			if err := rows.Scan(&item.EffectiveFrom, &item.LockerSize, &a, &b, &c, &d, &item.SourcePage); err != nil {
				models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
				return
			}
			item.CatAMetro = nullIntPtr(a)
			item.CatBUrban = nullIntPtr(b)
			item.CatCSemiUrban = nullIntPtr(c)
			item.CatDRural = nullIntPtr(d)
			out = append(out, item)
		}
		if err := rows.Err(); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
		return
	}

	query := `SELECT effective_from, locker_size, branch_category, branch_tier_hint, annual_rent_inr, source_page FROM v_locker_charges_active WHERE 1=1`
	var args []any
	if size != "" {
		query += ` AND locker_size = ?`
		args = append(args, size)
	}
	if branchCat != "" {
		query += ` AND branch_category = ?`
		args = append(args, branchCat)
	}
	if branchTier != "" {
		query += ` AND LOWER(branch_tier_hint) LIKE '%' || LOWER(?) || '%'`
		args = append(args, branchTier)
	}
	query += ` ORDER BY annual_rent_inr ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.LockerCharge, 0)
	for rows.Next() {
		var item models.LockerCharge
		if err := rows.Scan(&item.EffectiveFrom, &item.LockerSize, &item.BranchCategory, &item.BranchTierHint, &item.AnnualRentINR, &item.SourcePage); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) CreditCardProducts(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	norm := normalizeCardQuery(name)

	query := `
		SELECT effective_from, id, card_name, card_name_norm, fee_frequency, base_fee_inr,
		       plus_applicable_taxes, fee_raw_text, forex_markup_pct,
		       revolving_rate_monthly, revolving_rate_annual, cash_advance_waived, source_page
		FROM v_credit_cards_active WHERE 1=1`
	var args []any
	if name != "" {
		query += ` AND (LOWER(card_name) LIKE '%' || LOWER(?) || '%' OR card_name_norm LIKE '%' || ? || '%')`
		args = append(args, name, norm)
	}
	query += ` ORDER BY id ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.CreditCardProduct, 0)
	for rows.Next() {
		var item models.CreditCardProduct
		var plusTax, cashWaived int
		var forex sql.NullFloat64
		if err := rows.Scan(
			&item.EffectiveFrom, &item.ID, &item.CardName, &item.CardNameNorm,
			&item.FeeFrequency, &item.BaseFeeINR, &plusTax, &item.FeeRawText,
			&forex, &item.RevolvingRateMonthly, &item.RevolvingRateAnnual,
			&cashWaived, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		item.PlusApplicableTaxes = plusTax == 1
		item.CashAdvanceWaived = cashWaived == 1
		item.ForexMarkupPct = nullFloat64Ptr(forex)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) DebitCardProducts(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	name := strings.TrimSpace(r.URL.Query().Get("name"))
	norm := normalizeCardQuery(name)

	query := `
		SELECT effective_from, id, card_name, card_name_norm, base_annual_fee_inr,
		       waiver_conditions, cross_currency_markup, gst_note, source_page
		FROM v_debit_cards_active WHERE 1=1`
	var args []any
	if name != "" {
		query += ` AND (LOWER(card_name) LIKE '%' || LOWER(?) || '%' OR card_name_norm LIKE '%' || ? || '%')`
		args = append(args, name, norm)
	}
	query += ` ORDER BY id ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.DebitCardProduct, 0)
	for rows.Next() {
		var item models.DebitCardProduct
		if err := rows.Scan(
			&item.EffectiveFrom, &item.ID, &item.CardName, &item.CardNameNorm,
			&item.BaseAnnualFeeINR, &item.WaiverConditions, &item.CrossCurrencyMarkup,
			&item.GSTNote, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) TransferCharges(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	mode := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("mode")))
	direction := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("direction")))

	var hasAmount bool
	var amountINR int64
	if amtStr := strings.TrimSpace(r.URL.Query().Get("amount")); amtStr != "" {
		v, err := strconv.ParseInt(amtStr, 10, 64)
		if err != nil || v < 0 {
			models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "amount must be a non-negative integer INR amount"})
			return
		}
		hasAmount = true
		amountINR = v
	}

	query := `
		SELECT effective_from, transfer_mode, direction, min_amount_inr, max_amount_inr,
		       fee_amount_inr, fee_display, source_page
		FROM v_transfer_charges_active WHERE 1=1`
	var args []any
	if mode != "" {
		query += ` AND transfer_mode = ?`
		args = append(args, mode)
	}
	if direction != "" {
		query += ` AND direction = ?`
		args = append(args, direction)
	}
	if hasAmount {
		query += ` AND (min_amount_inr IS NULL OR min_amount_inr <= ?) AND (max_amount_inr IS NULL OR ? <= max_amount_inr)`
		args = append(args, amountINR, amountINR)
	}

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.TransferCharge, 0)
	for rows.Next() {
		var item models.TransferCharge
		var minA, maxA sql.NullInt64
		var fee sql.NullFloat64
		if err := rows.Scan(
			&item.EffectiveFrom, &item.TransferMode, &item.Direction,
			&minA, &maxA, &fee, &item.FeeDisplay, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		item.MinAmountINR = nullInt64Ptr(minA)
		item.MaxAmountINR = nullInt64Ptr(maxA)
		item.FeeAmountINR = nullFloat64Ptr(fee)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func (rc *RatesController) ServiceCharges(w http.ResponseWriter, r *http.Request) {
	if !rc.ensureDB(w) {
		return
	}
	category := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("category")))
	scope := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("scope")))
	q := strings.TrimSpace(r.URL.Query().Get("q"))

	query := `
		SELECT effective_from, id, service_category, charge_name, direction_or_scope,
		       min_amount_inr, max_amount_inr, fee_amount_inr, fee_display, source_page
		FROM v_service_charges_active WHERE 1=1`
	var args []any
	if category != "" {
		query += ` AND service_category = ?`
		args = append(args, category)
	}
	if scope != "" {
		query += ` AND direction_or_scope = ?`
		args = append(args, scope)
	}
	if q != "" {
		query += ` AND (LOWER(charge_name) LIKE '%' || LOWER(?) || '%' OR LOWER(fee_display) LIKE '%' || LOWER(?) || '%' OR LOWER(service_category) LIKE '%' || LOWER(?) || '%')`
		args = append(args, q, q, q)
	}
	query += ` ORDER BY id ASC`

	rows, err := rc.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	defer rows.Close()

	out := make([]models.ServiceCharge, 0)
	for rows.Next() {
		var item models.ServiceCharge
		var minA, maxA sql.NullInt64
		var fee sql.NullFloat64
		if err := rows.Scan(
			&item.EffectiveFrom, &item.ID, &item.ServiceCategory, &item.ChargeName, &item.DirectionOrScope,
			&minA, &maxA, &fee, &item.FeeDisplay, &item.SourcePage,
		); err != nil {
			models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
			return
		}
		item.MinAmountINR = nullInt64Ptr(minA)
		item.MaxAmountINR = nullInt64Ptr(maxA)
		item.FeeAmountINR = nullFloat64Ptr(fee)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: out})
}

func calculateIncrementalSavingsInterest(residency string, balanceINR int64, slabs []models.SavingsInterestSlab) models.SavingsInterestCalc {
	calc := models.SavingsInterestCalc{
		Residency:  residency,
		BalanceINR: balanceINR,
		Breakdown:  make([]models.SavingsSlabBreakdown, 0),
	}

	var totalInterest float64
	for i := range slabs {
		s := slabs[i]
		if balanceINR >= s.MinBalanceINR && (s.MaxBalanceINR == nil || balanceINR < *s.MaxBalanceINR) {
			copySlab := s
			calc.MatchedSlab = &copySlab
		}

		if balanceINR <= s.MinBalanceINR {
			continue
		}
		upper := balanceINR
		if s.MaxBalanceINR != nil && *s.MaxBalanceINR < upper {
			upper = *s.MaxBalanceINR
		}
		amountInSlab := upper - s.MinBalanceINR
		if amountInSlab <= 0 {
			continue
		}

		var slabInterest float64
		if s.RatePct == nil {
			calc.ContactBranchRequired = true
		} else {
			slabInterest = float64(amountInSlab) * (*s.RatePct / 100.0)
			totalInterest += slabInterest
		}

		calc.Breakdown = append(calc.Breakdown, models.SavingsSlabBreakdown{
			SlabCode:       s.SlabCode,
			SlabLabel:      s.SlabLabel,
			AmountInSlab:   amountInSlab,
			RatePct:        s.RatePct,
			AnnualInterest: slabInterest,
		})
	}

	calc.TotalAnnualInterest = totalInterest
	if balanceINR > 0 {
		calc.EffectiveRatePct = (totalInterest / float64(balanceINR)) * 100.0
	}
	return calc
}

func parseTenureDays(r *http.Request) (int, bool) {
	if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return 0, false
		}
		return v, true
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("months")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return 0, false
		}
		if v == 12 {
			return 365, true
		}
		return v * 30, true
	}
	if raw := strings.TrimSpace(r.URL.Query().Get("years")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return 0, false
		}
		return v * 365, true
	}
	return 0, true
}

func normalizeCardQuery(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "+", " plus")
	return strings.Join(strings.Fields(s), " ")
}

func buildFTSPrefixQuery(raw string) string {
	cleaned := strings.ReplaceAll(strings.ToLower(raw), "+", " plus ")
	var tokens []string
	var cur strings.Builder
	for _, r := range cleaned {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(r)
		} else if cur.Len() > 0 {
			tokens = append(tokens, cur.String()+"*")
			cur.Reset()
		}
	}
	if cur.Len() > 0 {
		tokens = append(tokens, cur.String()+"*")
	}
	return strings.Join(tokens, " ")
}

func nullIntPtr(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	i := int(v.Int64)
	return &i
}

func nullInt64Ptr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Int64
	return &x
}

func nullFloat64Ptr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	x := v.Float64
	return &x
}
