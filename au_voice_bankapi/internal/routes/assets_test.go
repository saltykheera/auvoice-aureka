package routes_test

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"bank-backend/internal/db"
	"bank-backend/internal/models"
)

func TestAssetsKBVerificationQueries(t *testing.T) {
	h := setupTestServer(t)

	// 1. get_loan_product("au_personal_loan")
	res1 := doJSON(t, h, http.MethodGet, "/api/v1/assets/products/au_personal_loan", "", nil)
	if res1.Code != http.StatusOK {
		t.Fatalf("expected 200 for au_personal_loan, got %d: %s", res1.Code, res1.Body.String())
	}
	body1 := res1.Body.String()
	for _, want := range []string{"1500000", `"min_tenure_months":12`, `"max_tenure_months":60`, `"max_pct":4`, `"min_inr":2000`, "before_6_months", "6_to_12_months", "after_12_months"} {
		if !strings.Contains(body1, want) {
			t.Fatalf("expected %s in au_personal_loan response, got: %s", want, body1)
		}
	}

	// 2. get_loan_product("lease_rental_discounting") -> resolves to au_term_loan + highlights escrow repayment
	res2 := doJSON(t, h, http.MethodGet, "/api/v1/assets/products/lease_rental_discounting", "", nil)
	if res2.Code != http.StatusOK {
		t.Fatalf("expected 200 for lease_rental_discounting, got %d: %s", res2.Code, res2.Body.String())
	}
	body2 := res2.Body.String()
	if !strings.Contains(body2, `"id":"au_term_loan"`) || !strings.Contains(body2, `"escrow_repayment":true`) {
		t.Fatalf("expected au_term_loan + matched_sub_product with escrow_repayment, got: %s", body2)
	}

	// 3. filter_loan_products(collateral_required="no") -> includes au_personal_loan and au_working_capital_loans
	res3 := doJSON(t, h, http.MethodGet, "/api/v1/assets/products?collateral_required=no", "", nil)
	if res3.Code != http.StatusOK {
		t.Fatalf("expected 200 for collateral_required=no, got %d: %s", res3.Code, res3.Body.String())
	}
	body3 := res3.Body.String()
	if !strings.Contains(body3, "au_personal_loan") || !strings.Contains(body3, "au_working_capital_loans") || !strings.Contains(body3, "20000000") {
		t.Fatalf("expected au_personal_loan and au_working_capital_loans (Rs 2Cr OD), got: %s", body3)
	}
	if !strings.Contains(body3, `"mode":"compact"`) {
		t.Fatalf("expected compact mode when >2 products match, got: %s", body3)
	}

	// 4. filter_loan_products(no_credit_history_ok=True) -> returns 3 vehicle products
	res4 := doJSON(t, h, http.MethodGet, "/api/v1/assets/products?no_credit_history_ok=true", "", nil)
	if res4.Code != http.StatusOK {
		t.Fatalf("expected 200 for no_credit_history_ok=true, got %d: %s", res4.Code, res4.Body.String())
	}
	body4 := res4.Body.String()
	for _, want := range []string{"au_vehicle_loan", "au_loan_against_vehicle", "au_business_vehicle_loan"} {
		if !strings.Contains(body4, want) {
			t.Fatalf("expected %s in no_credit_history_ok=true response, got: %s", want, body4)
		}
	}

	// 5. filter_loan_products(no_income_proof_only=True) -> returns au_gold_loan (full mode, Rs 10L)
	res5 := doJSON(t, h, http.MethodGet, "/api/v1/assets/products?no_income_proof_only=true", "", nil)
	if res5.Code != http.StatusOK {
		t.Fatalf("expected 200 for no_income_proof_only=true, got %d: %s", res5.Code, res5.Body.String())
	}
	body5 := res5.Body.String()
	if !strings.Contains(body5, "au_gold_loan") || !strings.Contains(body5, "1000000") || !strings.Contains(body5, `"mode":"full"`) {
		t.Fatalf("expected au_gold_loan up to 10L in full mode, got: %s", body5)
	}

	// 6. search_loan_kb("RTO NOC") -> vehicle loan product(s) with closure documents & deduped
	res6 := doJSON(t, h, http.MethodGet, "/api/v1/assets/search?q=RTO+NOC", "", nil)
	if res6.Code != http.StatusOK {
		t.Fatalf("expected 200 for RTO NOC search, got %d: %s", res6.Code, res6.Body.String())
	}
	var search6 struct {
		Data []models.AssetSearchResult `json:"data"`
	}
	if err := json.Unmarshal(res6.Body.Bytes(), &search6); err != nil {
		t.Fatalf("decode search6: %v", err)
	}
	if len(search6.Data) == 0 || !strings.Contains(res6.Body.String(), "No Objection Certificate (NOC) addressed to the RTO") {
		t.Fatalf("expected vehicle closure NOC docs in search6, got: %s", res6.Body.String())
	}
	hasVeh, hasBizVeh := false, false
	for _, r := range search6.Data {
		if r.ID == "au_vehicle_loan" {
			hasVeh = true
		}
		if r.ID == "au_business_vehicle_loan" {
			hasBizVeh = true
		}
	}
	if hasVeh && hasBizVeh {
		t.Fatalf("expected au_business_vehicle_loan to be deduplicated for generic RTO NOC query")
	}

	// 7. search_loan_kb("22 carat LTV") -> returns au_gold_loan (84% max LTV, 18-22 carats)
	res7 := doJSON(t, h, http.MethodGet, "/api/v1/assets/search?q=22+carat+LTV", "", nil)
	if res7.Code != http.StatusOK {
		t.Fatalf("expected 200 for 22 carat LTV search, got %d: %s", res7.Code, res7.Body.String())
	}
	body7 := res7.Body.String()
	if !strings.Contains(body7, "au_gold_loan") || !strings.Contains(body7, `"ltv_max_pct":84`) {
		t.Fatalf("expected au_gold_loan with 84%% LTV, got: %s", body7)
	}

	// 8. search_loan_kb("Kirana unregistered") -> returns au_micro_business_loan
	res8 := doJSON(t, h, http.MethodGet, "/api/v1/assets/search?q=Kirana+unregistered", "", nil)
	if res8.Code != http.StatusOK {
		t.Fatalf("expected 200 for Kirana unregistered search, got %d: %s", res8.Code, res8.Body.String())
	}
	if !strings.Contains(res8.Body.String(), "au_micro_business_loan") {
		t.Fatalf("expected au_micro_business_loan, got: %s", res8.Body.String())
	}
}

func openOrSeedAssetsTestDB(t *testing.T) *sql.DB {
	t.Helper()
	realPath := filepath.Join("..", "..", "data", "assets_kb.db")
	if _, err := os.Stat(realPath); err == nil {
		conn, err := db.ConnectAssetsPath(realPath)
		if err != nil {
			t.Fatalf("connect assets test db: %v", err)
		}
		return conn
	}

	tmpPath := filepath.Join(t.TempDir(), "assets_fixture.db")
	conn, err := db.ConnectPath(tmpPath)
	if err != nil {
		t.Fatalf("create fixture assets db: %v", err)
	}
	if err := db.InitAssetsSchema(conn); err != nil {
		t.Fatalf("init fixture assets schema: %v", err)
	}
	fixtureSQL := `
	INSERT INTO loan_products(id, category, name, payload) VALUES
	('au_personal_loan','personal_loan','AU Personal Loan','{"id":"au_personal_loan","name":"AU Personal Loan","category":"personal_loan","overview":"Unsecured personal loan","collateral":{"required":"no","collateral_free_max_inr":1500000},"loan_terms":{"min_amount_inr":null,"max_amount_inr":1500000,"min_tenure_months":12,"max_tenure_months":60},"eligibility":{"min_age_years":21},"fees_and_charges":{"processing_fee":{"max_pct":4.0,"min_inr":2000},"foreclosure_prepayment_rules":[{"window":"before_6_months","allowed":false},{"window":"6_to_12_months","allowed":true,"fee_pct":5.0},{"window":"after_12_months","allowed":true,"fee_pct":3.0}]},"sub_products":[]}'),
	('au_working_capital_loans','working_capital_loan','AU Working Capital Loans','{"id":"au_working_capital_loans","name":"AU Working Capital Loans","category":"working_capital_loan","overview":"CC & OD","collateral":{"required":"conditional","collateral_free_max_inr":20000000},"loan_terms":{},"eligibility":{},"sub_products":[{"id":"overdraft_facility","name":"Overdraft Facility (OD)","collateral_required":"conditional"}]}'),
	('au_term_loan','business_term_loan','AU Business Term Loan','{"id":"au_term_loan","name":"AU Business Term Loan","category":"business_term_loan","overview":"Term loan & LRD","collateral":{"required":"conditional"},"loan_terms":{},"eligibility":{},"sub_products":[{"id":"lease_rental_discounting","name":"Lease Rental Discounting (LRD)","escrow_repayment":true,"key_features":["Repayment through an escrow account"]}]}'),
	('au_vehicle_loan','vehicle_loan','AU Vehicle Loan','{"id":"au_vehicle_loan","name":"AU Vehicle Loan","category":"vehicle_loan","overview":"Vehicle loans","collateral":{"required":"yes"},"loan_terms":{},"eligibility":{"min_age_years":18,"no_credit_history_eligible":true},"documents_on_closure":["No Objection Certificate (NOC) addressed to the RTO"],"sub_products":[{"id":"car_loan","name":"Car Loan"}]}'),
	('au_loan_against_vehicle','loan_against_vehicle','AU Loan Against Vehicle','{"id":"au_loan_against_vehicle","name":"AU Loan Against Vehicle","category":"loan_against_vehicle","overview":"LAV","collateral":{"required":"yes"},"loan_terms":{},"eligibility":{"no_credit_history_eligible":true},"documents_on_closure":["No Objection Certificate (NOC) addressed to the RTO"],"sub_products":[]}'),
	('au_business_vehicle_loan','business_vehicle_loan','AU Business Vehicle Loan','{"id":"au_business_vehicle_loan","name":"AU Business Vehicle Loan","category":"business_vehicle_loan","overview":"Business vehicle","collateral":{"required":"yes"},"loan_terms":{},"eligibility":{"min_age_years":18,"no_credit_history_eligible":true},"documents_on_closure":["No Objection Certificate (NOC) addressed to the RTO"],"sub_products":[]}'),
	('au_gold_loan','gold_loan','AU Gold Loan','{"id":"au_gold_loan","name":"AU Gold Loan","category":"gold_loan","overview":"Gold loan","collateral":{"required":"yes","ltv_max_pct":84,"gold_purity_carats":"18-22"},"loan_terms":{"min_amount_inr":20000},"eligibility":{"min_age_years":18,"max_age_years":70,"no_income_proof_max_inr":1000000},"sub_products":[]}'),
	('au_micro_business_loan','micro_business_loan','AU Micro Business Loan','{"id":"au_micro_business_loan","name":"AU Micro Business Loan","category":"micro_business_loan","overview":"MBL","collateral":{"required":"yes"},"loan_terms":{"min_amount_inr":200000},"eligibility":{"unregistered_business_eligible":true,"customer_segments":["Kirana stores"]},"sub_products":[]}');
	INSERT INTO loan_sub_products VALUES ('lease_rental_discounting','au_term_loan','Lease Rental Discounting (LRD)','yes');
	INSERT INTO loan_products_fts VALUES
		('au_vehicle_loan','AU Vehicle Loan','Car Loan','No Objection Certificate (NOC) addressed to the RTO'),
		('au_business_vehicle_loan','AU Business Vehicle Loan','','No Objection Certificate (NOC) addressed to the RTO'),
		('au_gold_loan','AU Gold Loan','','Gold jewellery 18-22 carats purity LTV 84%'),
		('au_micro_business_loan','AU Micro Business Loan','','Kirana stores unregistered businesses eligible');
	`
	if _, err := conn.Exec(fixtureSQL); err != nil {
		t.Fatalf("seed fixture assets db: %v", err)
	}
	if _, err := conn.Exec(`PRAGMA journal_mode = DELETE; VACUUM;`); err != nil {
		t.Fatalf("vacuum fixture assets db: %v", err)
	}
	_ = conn.Close()

	roConn, err := db.ConnectAssetsPath(tmpPath)
	if err != nil {
		t.Fatalf("reopen fixture assets db ro: %v", err)
	}
	return roConn
}
