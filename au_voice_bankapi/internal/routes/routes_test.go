package routes_test

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bank-backend/internal/db"
	"bank-backend/internal/models"
	"bank-backend/internal/routes"
)

func setupTestServer(t *testing.T) http.Handler {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	conn, err := db.ConnectPath(dbPath)
	if err != nil {
		t.Fatalf("connect test db: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	if err := db.InitSchema(conn); err != nil {
		t.Fatalf("init schema: %v", err)
	}
	csvDir := filepath.Join("..", "..", "data")
	if _, err := os.Stat(filepath.Join(csvDir, "accdebitmap.csv")); err != nil {
		csvDir = filepath.Join("..", "..", "data", "bank_writedb")
	}
	if _, err := db.SeedFromCSVDir(conn, csvDir, false); err != nil {
		t.Fatalf("seed csv: %v", err)
	}

	ratesConn := openOrSeedRatesTestDB(t)
	t.Cleanup(func() { _ = ratesConn.Close() })

	kbConn := openOrSeedKBTestDB(t)
	t.Cleanup(func() { _ = kbConn.Close() })

	assetsConn := openOrSeedAssetsTestDB(t)
	t.Cleanup(func() { _ = assetsConn.Close() })

	wealthConn := openOrSeedWealthTestDB(t)
	t.Cleanup(func() { _ = wealthConn.Close() })

	spec, err := os.ReadFile(filepath.Join("..", "..", "openapi.yaml"))
	if err != nil {
		t.Fatalf("read openapi.yaml: %v", err)
	}
	logger := slog.New(slog.NewJSONHandler(io.Discard, nil))
	return routes.NewRouter(logger, conn, ratesConn, kbConn, assetsConn, wealthConn, spec)
}

func doJSON(t *testing.T, handler http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestDocsAndOpenAPIEndpoints(t *testing.T) {
	h := setupTestServer(t)

	docsRes := doJSON(t, h, http.MethodGet, "/docs", "", nil)
	if docsRes.Code != http.StatusOK || !strings.Contains(docsRes.Body.String(), "SwaggerUIBundle") {
		t.Fatalf("expected 200 Swagger UI HTML at /docs, got %d", docsRes.Code)
	}

	specRes := doJSON(t, h, http.MethodGet, "/openapi.yaml", "", nil)
	if specRes.Code != http.StatusOK || !strings.Contains(specRes.Body.String(), "openapi: 3.0.3") {
		t.Fatalf("expected 200 OpenAPI YAML at /openapi.yaml, got %d", specRes.Code)
	}
}

func TestVoiceAgentAuthAndReads(t *testing.T) {
	h := setupTestServer(t)

	// 1. Reject wrong name for valid mobile number
	badAuth := doJSON(t, h, http.MethodPost, "/api/v1/auth/verify", "", map[string]string{
		"customer_name": "Wrong Name",
		"mobile_no":     "8558990517",
	})
	if badAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched name, got %d: %s", badAuth.Code, badAuth.Body.String())
	}

	// 2. Verify with case-insensitive full name + mobile number (Rahul Pillai, 3 accounts)
	okAuth := doJSON(t, h, http.MethodPost, "/api/v1/auth/verify", "", map[string]string{
		"customer_name": "  rahul pillai ",
		"mobile_no":     "8558990517",
	})
	if okAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 on verify, got %d: %s", okAuth.Code, okAuth.Body.String())
	}

	var authEnvelope struct {
		Success bool                      `json:"success"`
		Data    models.AuthVerifyResponse `json:"data"`
	}
	if err := json.Unmarshal(okAuth.Body.Bytes(), &authEnvelope); err != nil {
		t.Fatalf("decode verify response: %v", err)
	}
	if !authEnvelope.Success || !authEnvelope.Data.Verified || authEnvelope.Data.Token == "" {
		t.Fatalf("unexpected verify payload: %+v", authEnvelope)
	}
	if authEnvelope.Data.CIFID != "CIF100007" {
		t.Fatalf("expected CIF100007, got %s", authEnvelope.Data.CIFID)
	}
	if authEnvelope.Data.Context == nil || len(authEnvelope.Data.Context.SavingsAccounts) != 3 {
		t.Fatalf("expected 3 savings accounts in context, got %+v", authEnvelope.Data.Context)
	}
	expectedCounts := map[string]int{"0008": 3, "0009": 5, "0010": 4}
	for _, acc := range authEnvelope.Data.Context.SavingsAccounts {
		if want := expectedCounts[acc.Last4]; len(acc.RecentTransactions) != want {
			t.Fatalf("expected %d recent txns for account %s, got %d", want, acc.Last4, len(acc.RecentTransactions))
		}
		if acc.LinkedDebitCard == "" {
			t.Fatalf("expected linked_debit_card on account %s", acc.Last4)
		}
	}

	token := authEnvelope.Data.Token

	// 3. Cross-customer access must be forbidden
	forbidden := doJSON(t, h, http.MethodGet, "/api/v1/customers/CIF100001/context", token, nil)
	if forbidden.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-customer read, got %d", forbidden.Code)
	}

	// 4. Account-specific last4 transactions lookup with DEBIT filter on account 0009
	acctTxns := doJSON(t, h, http.MethodGet, "/api/v1/customers/CIF100007/accounts/0009/transactions?limit=3&type=DEBIT", token, nil)
	if acctTxns.Code != http.StatusOK {
		t.Fatalf("expected 200 for account transactions, got %d: %s", acctTxns.Code, acctTxns.Body.String())
	}
	var txnResp struct {
		Success bool                 `json:"success"`
		Data    []models.Transaction `json:"data"`
	}
	if err := json.Unmarshal(acctTxns.Body.Bytes(), &txnResp); err != nil {
		t.Fatalf("decode txns: %v", err)
	}
	if len(txnResp.Data) == 0 || len(txnResp.Data) > 3 {
		t.Fatalf("expected 1..3 debit txns, got %d", len(txnResp.Data))
	}
	for _, tx := range txnResp.Data {
		if tx.Type != "DEBIT" || tx.AccountLast4 != "0009" {
			t.Fatalf("unexpected txn filter result: %+v", tx)
		}
	}
}

func TestVoiceAgentCRUDOperations(t *testing.T) {
	h := setupTestServer(t)

	// Authenticate Anjali Sharma (CIF100001)
	authRes := doJSON(t, h, http.MethodPost, "/api/v1/auth/verify", "", map[string]string{
		"customer_name": "Anjali Sharma",
		"mobile_no":     "7107420369",
	})
	if authRes.Code != http.StatusOK {
		t.Fatalf("verify failed: %d %s", authRes.Code, authRes.Body.String())
	}
	var authEnvelope struct {
		Data models.AuthVerifyResponse `json:"data"`
	}
	_ = json.Unmarshal(authRes.Body.Bytes(), &authEnvelope)
	token := authEnvelope.Data.Token

	// 1. Sensitive endpoints (profile mobile update & creating transactions) must not exist
	profDel := doJSON(t, h, http.MethodPatch, "/api/v1/customers/CIF100001/profile", token, map[string]any{
		"mobile_no": "9999900001",
		"confirmed": true,
	})
	if profDel.Code != http.StatusNotFound && profDel.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 404/405 for disabled profile update, got %d", profDel.Code)
	}
	txnDel := doJSON(t, h, http.MethodPost, "/api/v1/customers/CIF100001/transactions", token, map[string]any{
		"account_ref":     "0001",
		"txn_type":        "DEBIT",
		"amount":          2500,
		"txn_description": "UPI Payment",
		"confirmed":       true,
	})
	if txnDel.Code != http.StatusMethodNotAllowed && txnDel.Code != http.StatusNotFound {
		t.Fatalf("expected 404/405 for disabled transaction creation, got %d", txnDel.Code)
	}

	// 2. Toggle debit card controls without confirmation -> 428
	noConfirm := doJSON(t, h, http.MethodPatch, "/api/v1/customers/CIF100001/debit-cards/controls", token, map[string]any{
		"ecom_enabled": true,
		"confirmed":    false,
	})
	if noConfirm.Code != http.StatusPreconditionRequired {
		t.Fatalf("expected 428 without confirmed:true, got %d", noConfirm.Code)
	}

	// 3. Toggle debit card controls with confirmed:true
	okControls := doJSON(t, h, http.MethodPatch, "/api/v1/customers/CIF100001/debit-cards/controls", token, map[string]any{
		"ecom_enabled": true,
		"atm_enabled":  true,
		"confirmed":    true,
	})
	if okControls.Code != http.StatusOK {
		t.Fatalf("expected 200 on controls update, got %d: %s", okControls.Code, okControls.Body.String())
	}

	// 4. Temporary block then unblock debit card
	blockRes := doJSON(t, h, http.MethodPost, "/api/v1/customers/CIF100001/debit-cards/block", token, map[string]any{
		"block_type": "TEMPORARY",
		"confirmed":  true,
	})
	if blockRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on temporary block, got %d: %s", blockRes.Code, blockRes.Body.String())
	}
	unblockRes := doJSON(t, h, http.MethodPost, "/api/v1/customers/CIF100001/debit-cards/unblock", token, map[string]any{
		"confirmed": true,
	})
	if unblockRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on unblock, got %d: %s", unblockRes.Code, unblockRes.Body.String())
	}

	// 5. Permanent credit card block cannot be unblocked -> 409 Conflict
	permBlock := doJSON(t, h, http.MethodPost, "/api/v1/customers/CIF100001/credit-cards/block", token, map[string]any{
		"block_type": "PERMANENT",
		"confirmed":  true,
	})
	if permBlock.Code != http.StatusOK {
		t.Fatalf("expected 200 on permanent block, got %d: %s", permBlock.Code, permBlock.Body.String())
	}
	unblockPerm := doJSON(t, h, http.MethodPost, "/api/v1/customers/CIF100001/credit-cards/unblock", token, map[string]any{
		"confirmed": true,
	})
	if unblockPerm.Code != http.StatusConflict {
		t.Fatalf("expected 409 on unblocking permanent block, got %d: %s", unblockPerm.Code, unblockPerm.Body.String())
	}

	// 6. Verify audit logs recorded actions
	auditRes := doJSON(t, h, http.MethodGet, "/api/v1/audit/logs?cif_id=CIF100001", "", nil)
	if auditRes.Code != http.StatusOK {
		t.Fatalf("expected 200 on audit logs, got %d", auditRes.Code)
	}
}

func TestRatesAndChargesEndpoints(t *testing.T) {
	h := setupTestServer(t)

	// 1. Meta
	meta := doJSON(t, h, http.MethodGet, "/api/v1/rates/meta", "", nil)
	if meta.Code != http.StatusOK || !strings.Contains(meta.Body.String(), "AU_RATES_AT_A_GLANCE") {
		t.Fatalf("unexpected meta response: %d %s", meta.Code, meta.Body.String())
	}

	// 2. FTS5 search with voice-like "zenith+" punctuation
	search := doJSON(t, h, http.MethodGet, "/api/v1/rates/search?q=zenith+&type=CREDIT_CARD", "", nil)
	if search.Code != http.StatusOK || !strings.Contains(search.Body.String(), "Zenith+ Card") {
		t.Fatalf("unexpected FTS search response: %d %s", search.Code, search.Body.String())
	}

	// 3. Savings variants & incremental interest calculator (balance=400000)
	variants := doJSON(t, h, http.MethodGet, "/api/v1/rates/savings/variants?residency=DOMESTIC&variant=Value", "", nil)
	if variants.Code != http.StatusOK || !strings.Contains(variants.Body.String(), "Value Savings Account") {
		t.Fatalf("unexpected savings variants response: %d %s", variants.Code, variants.Body.String())
	}
	calcRes := doJSON(t, h, http.MethodGet, "/api/v1/rates/savings/interest?residency=DOMESTIC&balance=400000", "", nil)
	if calcRes.Code != http.StatusOK {
		t.Fatalf("unexpected savings interest calc response: %d %s", calcRes.Code, calcRes.Body.String())
	}
	var calcEnvelope struct {
		Data models.SavingsInterestCalc `json:"data"`
	}
	_ = json.Unmarshal(calcRes.Body.Bytes(), &calcEnvelope)
	// 0-1L @2.5% (2500) + 1-3L @2.5% (5000) + 3-4L @2.75% (2750) = 10250
	if calcEnvelope.Data.TotalAnnualInterest != 10250 {
		t.Fatalf("expected 10250 annual interest for 4L, got %v", calcEnvelope.Data.TotalAnnualInterest)
	}

	// 4. FD rate lookup by months=12 & senior citizen
	fdRes := doJSON(t, h, http.MethodGet, "/api/v1/rates/fd?residency=DOMESTIC&customer_type=SENIOR_CITIZEN&callable=true&months=12", "", nil)
	if fdRes.Code != http.StatusOK || !strings.Contains(fdRes.Body.String(), "6 Months 1 Day to 12 Months") {
		t.Fatalf("unexpected FD response: %d %s", fdRes.Code, fdRes.Body.String())
	}

	// 5. FCNR, Loans, Lockers, Credit Cards, Debit Cards
	for _, path := range []string{
		"/api/v1/rates/fcnr?currency=USD&years=2",
		"/api/v1/rates/loans?variant=Car+New",
		"/api/v1/rates/lockers?size=MEDIUM&branch_tier=Urban",
		"/api/v1/rates/credit-cards?name=zenith+",
		"/api/v1/rates/debit-cards?name=royale",
		"/api/v1/rates/charges?category=CHEQUE_RETURN&scope=SAVINGS",
	} {
		res := doJSON(t, h, http.MethodGet, path, "", nil)
		if res.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d: %s", path, res.Code, res.Body.String())
		}
	}

	// 6. Transfer charge slab lookup for IMPS OUTWARD ₹50,000 -> Rs. 5
	trRes := doJSON(t, h, http.MethodGet, "/api/v1/rates/transfers?mode=IMPS&direction=OUTWARD&amount=50000", "", nil)
	if trRes.Code != http.StatusOK || !strings.Contains(trRes.Body.String(), "Above Rs. 10,000 to Rs. 1,00,000: Rs. 5") {
		t.Fatalf("unexpected transfer charge response: %d %s", trRes.Code, trRes.Body.String())
	}
}

func openOrSeedRatesTestDB(t *testing.T) *sql.DB {
	t.Helper()
	realPath := filepath.Join("..", "..", "data", "rate_at_glance.db")
	if _, err := os.Stat(realPath); err == nil {
		conn, err := db.ConnectRatesPath(realPath)
		if err != nil {
			t.Fatalf("connect rates test db: %v", err)
		}
		return conn
	}

	tmpPath := filepath.Join(t.TempDir(), "rates_fixture.db")
	conn, err := db.ConnectPath(tmpPath)
	if err != nil {
		t.Fatalf("create fixture rates db: %v", err)
	}
	fixtureSQL := `
	CREATE TABLE documents (doc_id INTEGER PRIMARY KEY, doc_code TEXT NOT NULL, title TEXT NOT NULL, bank_name TEXT NOT NULL, effective_from TEXT NOT NULL, superseded_at TEXT, is_active INTEGER NOT NULL DEFAULT 1, sha256_hash TEXT NOT NULL UNIQUE, disclaimer TEXT);
	CREATE TABLE savings_variants (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, residency TEXT NOT NULL, account_category TEXT NOT NULL, variant_name TEXT NOT NULL, urban_min_balance INTEGER, core_min_balance INTEGER, balance_metric TEXT NOT NULL, source_page INTEGER NOT NULL);
	CREATE TABLE savings_interest_slabs (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, residency TEXT NOT NULL, slab_code TEXT NOT NULL, slab_label TEXT NOT NULL, min_balance_inr INTEGER NOT NULL, max_balance_inr INTEGER, rate_pct REAL, special_note TEXT, source_page INTEGER NOT NULL);
	CREATE TABLE fd_rates (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, residency TEXT NOT NULL, is_callable INTEGER NOT NULL, customer_type TEXT NOT NULL, min_amount_inr INTEGER NOT NULL, max_amount_inr INTEGER NOT NULL, tenure_label TEXT NOT NULL, min_days INTEGER NOT NULL, max_days INTEGER NOT NULL, rate_pct REAL NOT NULL, source_page INTEGER NOT NULL);
	CREATE TABLE fcnr_rates (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, currency TEXT NOT NULL, amount_band TEXT NOT NULL, tenure_label TEXT NOT NULL, min_years INTEGER NOT NULL, max_years_excl INTEGER, rate_pct REAL NOT NULL, source_page INTEGER NOT NULL);
	CREATE TABLE loan_rates (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, loan_category TEXT NOT NULL, sub_variant TEXT NOT NULL, rate_type TEXT, tenure_slab TEXT, amount_range_text TEXT, max_rate_pct REAL NOT NULL, rate_display TEXT NOT NULL, processing_fee_text TEXT NOT NULL, notes TEXT, source_page INTEGER NOT NULL);
	CREATE TABLE locker_charges (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, locker_size TEXT NOT NULL, branch_category TEXT NOT NULL, branch_tier_hint TEXT NOT NULL, annual_rent_inr INTEGER NOT NULL, source_page INTEGER NOT NULL);
	CREATE TABLE credit_cards (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, card_name TEXT NOT NULL, card_name_norm TEXT NOT NULL, fee_frequency TEXT NOT NULL, base_fee_inr REAL NOT NULL, plus_applicable_taxes INTEGER NOT NULL, fee_raw_text TEXT NOT NULL, forex_markup_pct REAL, revolving_rate_monthly REAL NOT NULL, revolving_rate_annual REAL NOT NULL, cash_advance_waived INTEGER NOT NULL, source_page INTEGER NOT NULL);
	CREATE TABLE debit_cards (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, card_name TEXT NOT NULL, card_name_norm TEXT NOT NULL, base_annual_fee_inr REAL NOT NULL, waiver_conditions TEXT, cross_currency_markup TEXT NOT NULL, gst_note TEXT NOT NULL, source_page INTEGER NOT NULL);
	CREATE TABLE service_charges (id INTEGER PRIMARY KEY, doc_id INTEGER NOT NULL, service_category TEXT NOT NULL, charge_name TEXT NOT NULL, direction_or_scope TEXT NOT NULL, min_amount_inr INTEGER, max_amount_inr INTEGER, fee_amount_inr REAL, fee_display TEXT NOT NULL, source_page INTEGER NOT NULL);
	CREATE VIRTUAL TABLE product_search_fts USING fts5(entity_type, entity_id UNINDEXED, canonical_name, aliases);

	CREATE VIEW v_term_deposits_fd_active AS SELECT d.effective_from, f.residency, CASE f.is_callable WHEN 1 THEN 'CALLABLE' ELSE 'NON_CALLABLE' END AS deposit_type, f.is_callable, f.customer_type, f.min_amount_inr, f.max_amount_inr, f.tenure_label, f.min_days, f.max_days, f.rate_pct, f.source_page FROM fd_rates f JOIN documents d ON d.doc_id = f.doc_id AND d.is_active = 1;
	CREATE VIEW v_term_deposits_fd_overview AS SELECT d.effective_from, f.residency, f.tenure_label, f.min_days, f.max_days, '' AS callable_regular, '' AS callable_senior_citizen, '' AS non_callable_regular, f.source_page FROM fd_rates f JOIN documents d ON d.doc_id = f.doc_id AND d.is_active = 1;
	CREATE VIEW v_term_deposits_fcnr_active AS SELECT d.effective_from, fc.currency, fc.amount_band, fc.tenure_label, fc.min_years, fc.max_years_excl, fc.rate_pct, fc.source_page FROM fcnr_rates fc JOIN documents d ON d.doc_id = fc.doc_id AND d.is_active = 1;
	CREATE VIEW v_term_deposits_fcnr_overview AS SELECT d.effective_from, fc.currency AS currency_band, '' AS yr_1_to_2, '' AS yr_2_to_3, '' AS yr_3_to_4, '' AS yr_4_to_5, '' AS yr_5_max, fc.source_page FROM fcnr_rates fc JOIN documents d ON d.doc_id = fc.doc_id AND d.is_active = 1;
	CREATE VIEW v_loans_active AS SELECT d.effective_from, l.id, l.loan_category, l.sub_variant, l.rate_type, l.tenure_slab, l.amount_range_text, l.max_rate_pct, l.rate_display, l.processing_fee_text, l.notes, l.source_page FROM loan_rates l JOIN documents d ON d.doc_id = l.doc_id AND d.is_active = 1;
	CREATE VIEW v_loans_overview AS SELECT d.effective_from, l.loan_category, l.sub_variant, COALESCE(l.rate_type,'-') AS rate_type, '-' AS tenure_slabs, '-' AS amount_range, l.rate_display AS rate_of_interest, l.processing_fee_text AS processing_charges, COALESCE(l.notes,'') AS notes, l.source_page FROM loan_rates l JOIN documents d ON d.doc_id = l.doc_id AND d.is_active = 1;
	CREATE VIEW v_locker_charges_active AS SELECT d.effective_from, lc.locker_size, lc.branch_category, lc.branch_tier_hint, lc.annual_rent_inr, lc.source_page FROM locker_charges lc JOIN documents d ON d.doc_id = lc.doc_id AND d.is_active = 1;
	CREATE VIEW v_locker_charges_overview AS SELECT d.effective_from, lc.locker_size, lc.annual_rent_inr AS cat_a_metro, lc.annual_rent_inr AS cat_b_urban, lc.annual_rent_inr AS cat_c_semi_urban, lc.annual_rent_inr AS cat_d_rural, lc.source_page FROM locker_charges lc JOIN documents d ON d.doc_id = lc.doc_id AND d.is_active = 1;
	CREATE VIEW v_credit_cards_active AS SELECT d.effective_from, cc.id, cc.card_name, cc.card_name_norm, cc.fee_frequency, cc.base_fee_inr, cc.plus_applicable_taxes, cc.fee_raw_text, cc.forex_markup_pct, cc.revolving_rate_monthly, cc.revolving_rate_annual, cc.cash_advance_waived, cc.source_page FROM credit_cards cc JOIN documents d ON d.doc_id = cc.doc_id AND d.is_active = 1;
	CREATE VIEW v_debit_cards_active AS SELECT d.effective_from, dc.id, dc.card_name, dc.card_name_norm, dc.base_annual_fee_inr, COALESCE(dc.waiver_conditions,'-') AS waiver_conditions, dc.cross_currency_markup, dc.gst_note, dc.source_page FROM debit_cards dc JOIN documents d ON d.doc_id = dc.doc_id AND d.is_active = 1;
	CREATE VIEW v_service_charges_active AS SELECT d.effective_from, sc.id, sc.service_category, sc.charge_name, sc.direction_or_scope, sc.min_amount_inr, sc.max_amount_inr, sc.fee_amount_inr, sc.fee_display, sc.source_page FROM service_charges sc JOIN documents d ON d.doc_id = sc.doc_id AND d.is_active = 1;
	CREATE VIEW v_transfer_charges_active AS SELECT d.effective_from, sc.service_category AS transfer_mode, sc.direction_or_scope AS direction, sc.min_amount_inr, sc.max_amount_inr, sc.fee_amount_inr, sc.fee_display, sc.source_page FROM service_charges sc JOIN documents d ON d.doc_id = sc.doc_id AND d.is_active = 1 WHERE sc.service_category IN ('NEFT','IMPS','RTGS');

	INSERT INTO documents VALUES (1, 'AU_RATES_AT_A_GLANCE', 'Rates at a Quick Glance', 'AU Small Finance Bank', '2026-04-23', NULL, 1, 'fixturehash', 'T&C Apply.');
	INSERT INTO savings_variants VALUES (1, 1, 'DOMESTIC', 'SAVINGS', 'Value Savings Account', 10000, 5000, 'AMB', 1);
	INSERT INTO savings_interest_slabs VALUES
		(1, 1, 'DOMESTIC', '(a)', 'Less than 1L', 0, 100000, 2.5, '', 1),
		(2, 1, 'DOMESTIC', '(b)', '1L to < 3L', 100000, 300000, 2.5, '', 1),
		(3, 1, 'DOMESTIC', '(c)', '3L to < 5L', 300000, 500000, 2.75, '', 1);
	INSERT INTO fd_rates VALUES (1, 1, 'DOMESTIC', 1, 'SENIOR_CITIZEN', 1000, 30000000, '6 Months 1 Day to 12 Months', 181, 365, 6.85, 2);
	INSERT INTO fcnr_rates VALUES (1, 1, 'USD', '< 500000', '2 years & above but < 3 years', 2, 3, 4.65, 2);
	INSERT INTO loan_rates VALUES (1, 1, 'Vehicle Loan', 'Car New', 'FIXED', 'Up to 5 years', NULL, 15.0, 'Up to 15% p.a.', 'Up to 2%', '', 3);
	INSERT INTO locker_charges VALUES (1, 1, 'MEDIUM', 'B', 'Urban', 2400, 4);
	INSERT INTO credit_cards VALUES (1, 1, 'Zenith+ Card', 'zenith plus', 'ANNUAL', 4999, 1, 'Rs. 4999 + taxes', 0.99, 1.99, 23.88, 1, 5);
	INSERT INTO debit_cards VALUES (1, 1, 'AU Royale Debit Card', 'royale debit card', 1399, 'Rs. 499 for Savings Royale', '2.50%', 'Plus GST', 6);
	INSERT INTO service_charges VALUES
		(1, 1, 'IMPS', 'IMPS Money Transfer', 'OUTWARD', 10001, 100000, 5.0, 'Above Rs. 10,000 to Rs. 1,00,000: Rs. 5', 7),
		(2, 1, 'CHEQUE_RETURN', 'Cheque Return - Inward Returns', 'SAVINGS', NULL, NULL, 500.0, 'Rs. 500', 8);
	INSERT INTO product_search_fts VALUES ('CREDIT_CARD', 1, 'Zenith+ Card', 'Zenith+ Card zenith plus');
	`
	if _, err := conn.Exec(fixtureSQL); err != nil {
		t.Fatalf("seed fixture rates db: %v", err)
	}
	if err := db.InitCreditCardKBSchema(conn); err != nil {
		t.Fatalf("init credit card kb schema: %v", err)
	}
	if err := db.SeedLaksyaCreditCardKB(conn); err != nil {
		t.Fatalf("seed laksya credit card kb: %v", err)
	}
	return conn
}

func TestKBEndpoints(t *testing.T) {
	h := setupTestServer(t)

	// 1. Filter zero-balance savings accounts (summary=true)
	zeroRes := doJSON(t, h, http.MethodGet, "/api/v1/kb/products?category=savings&zero_balance=true&summary=true", "", nil)
	if zeroRes.Code != http.StatusOK || !strings.Contains(zeroRes.Body.String(), "au_digital_savings") {
		t.Fatalf("unexpected zero-balance KB response: %d %s", zeroRes.Code, zeroRes.Body.String())
	}

	// 2. Get specific product + section slicing + flags
	detailRes := doJSON(t, h, http.MethodGet, "/api/v1/kb/products/au_senior_citizen_savings?section=status", "", nil)
	if detailRes.Code != http.StatusOK || !strings.Contains(detailRes.Body.String(), "dq_005") {
		t.Fatalf("unexpected KB product detail response: %d %s", detailRes.Code, detailRes.Body.String())
	}

	// 3. FTS5 search (MediBuddy -> AU Senior Citizen Savings Account)
	ftsRes := doJSON(t, h, http.MethodGet, "/api/v1/kb/search?q=medibuddy", "", nil)
	if ftsRes.Code != http.StatusOK || !strings.Contains(ftsRes.Body.String(), "au_senior_citizen_savings") {
		t.Fatalf("unexpected KB FTS search response: %d %s", ftsRes.Code, ftsRes.Body.String())
	}

	// 4. Compare two products
	cmpRes := doJSON(t, h, http.MethodGet, "/api/v1/kb/compare?ids=au_royale_savings,au_digital_savings", "", nil)
	if cmpRes.Code != http.StatusOK || !strings.Contains(cmpRes.Body.String(), "AU Royale Savings Account") {
		t.Fatalf("unexpected KB compare response: %d %s", cmpRes.Code, cmpRes.Body.String())
	}

	// 5. Category overview for current_account and term_deposit
	for _, cat := range []string{"current_account", "term_deposit", "savings_account"} {
		catRes := doJSON(t, h, http.MethodGet, "/api/v1/kb/category/"+cat, "", nil)
		if catRes.Code != http.StatusOK {
			t.Fatalf("expected 200 for category %s, got %d: %s", cat, catRes.Code, catRes.Body.String())
		}
	}

	// 6. Data quality flags
	flagRes := doJSON(t, h, http.MethodGet, "/api/v1/kb/flags?status=active_notice", "", nil)
	if flagRes.Code != http.StatusOK || !strings.Contains(flagRes.Body.String(), "dq_004") {
		t.Fatalf("unexpected KB flags response: %d %s", flagRes.Code, flagRes.Body.String())
	}
}

func openOrSeedKBTestDB(t *testing.T) *sql.DB {
	t.Helper()
	realPath := filepath.Join("..", "..", "data", "casa_td_kb.db")
	if _, err := os.Stat(realPath); err == nil {
		conn, err := db.ConnectRatesPath(realPath)
		if err != nil {
			t.Fatalf("connect kb test db: %v", err)
		}
		return conn
	}

	tmpPath := filepath.Join(t.TempDir(), "kb_fixture.db")
	conn, err := db.ConnectPath(tmpPath)
	if err != nil {
		t.Fatalf("create fixture kb db: %v", err)
	}
	if err := db.InitKBSchema(conn); err != nil {
		t.Fatalf("init fixture kb schema: %v", err)
	}
	fixtureSQL := `
	INSERT INTO kb_metadata VALUES
		('metadata', '{"bank_name":"AU Small Finance Bank","schema_version":"2.0.0"}'),
		('term_deposits_meta', '{"overview":"Term deposits overview"}'),
		('current_accounts_meta', '{"overview":"Current accounts overview"}'),
		('referenced_missing_products', '[]');
	INSERT INTO kb_products VALUES
		('au_royale_savings','savings_account','AU Royale Savings Account','Premium Affluent','active',0,'AMB',100000,6.75,1,0,50,1,'Rs 1L AMB','{"id":"au_royale_savings","name":"AU Royale Savings Account","category":"savings_account","onboarding_status":"active","lounge_access":{"available":true},"key_benefits":["50% locker discount"]}'),
		('au_digital_savings','savings_account','AU Digital Savings Account','Digital','active',1,'NONE',0,6.75,0,0,NULL,0,'Zero balance','{"id":"au_digital_savings","name":"AU Digital Savings Account","category":"savings_account","onboarding_status":"active","balance_requirement":{"zero_balance_eligible":true}}'),
		('au_senior_citizen_savings','savings_account','AU Senior Citizen Savings Account','Senior Citizen','active',0,'AMB',10000,6.75,0,0,50,0,'Senior benefits','{"id":"au_senior_citizen_savings","name":"AU Senior Citizen Savings Account","category":"savings_account","onboarding_status":"active","status_note":"MediBuddy discontinued 1 July 2026"}'),
		('au_royale_business','current_account','AU Royale Business Program','Premium Businesses','active',0,'AMB',500000,NULL,0,0,NULL,0,'Rs 5L Group AMB','{"id":"au_royale_business","name":"AU Royale Business Program","category":"current_account","onboarding_status":"active"}'),
		('au_fixed_deposit','term_deposit','Fixed Deposit (FD)','General','active',0,'',1000,7.9,0,0,NULL,0,'Guaranteed returns','{"id":"au_fixed_deposit","name":"Fixed Deposit (FD)","category":"term_deposit","onboarding_status":"active","interest_rate_general_max_pct_pa":7.4,"interest_rate_senior_max_pct_pa":7.9}');
	INSERT INTO kb_data_quality_flags VALUES
		('dq_004','warning','active_notice','au_women_savings','New customer onboarding is discontinued.','Set discontinued'),
		('dq_005','warning','active_notice','au_senior_citizen_savings','MediBuddy discontinued 1 July 2026.','Documented cutoff');
	INSERT INTO kb_search_fts VALUES
		('au_royale_savings','savings_account','AU Royale Savings Account','Premium Affluent','Rs 1L AMB','50% locker discount','',''),
		('au_senior_citizen_savings','savings_account','AU Senior Citizen Savings Account','Senior Citizen','Senior benefits','Complimentary MediBuddy membership','','');
	`
	if _, err := conn.Exec(fixtureSQL); err != nil {
		t.Fatalf("seed fixture kb db: %v", err)
	}
	return conn
}
