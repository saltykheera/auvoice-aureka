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

func TestWealthAndInsuranceKBVerificationQueries(t *testing.T) {
	h := setupTestServer(t)

	// 1. get_wealth_or_insurance_product("au_3_in_1_account")
	res1 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/products/au_3_in_1_account", "", nil)
	if res1.Code != http.StatusOK {
		t.Fatalf("expected 200 for au_3_in_1_account, got %d: %s", res1.Code, res1.Body.String())
	}
	body1 := res1.Body.String()
	for _, want := range []string{`"account_opening_fee_inr":0`, "Savings Account", "Trading Account", "Demat Account", "Research 360", "AU 0101"} {
		if !strings.Contains(body1, want) {
			t.Fatalf("expected %q in au_3_in_1_account response, got: %s", want, body1)
		}
	}

	// 2. get_wealth_or_insurance_product("health_top_up_plan") -> resolves to au_health_insurance + matched_sub_plan
	res2 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/products/health_top_up_plan", "", nil)
	if res2.Code != http.StatusOK {
		t.Fatalf("expected 200 for health_top_up_plan, got %d: %s", res2.Code, res2.Body.String())
	}
	body2 := res2.Body.String()
	if !strings.Contains(body2, `"id":"au_health_insurance"`) || !strings.Contains(body2, "Top-Up / Super Top-Up Plans") {
		t.Fatalf("expected au_health_insurance + Top-Up / Super Top-Up Plans highlight, got: %s", body2)
	}

	// 3. search_wealth_and_insurance_kb("ARN-124591") -> returns au_mutual_funds with registration & validity dates
	res3 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/search?q=ARN-124591", "", nil)
	if res3.Code != http.StatusOK {
		t.Fatalf("expected 200 for ARN-124591 search, got %d: %s", res3.Code, res3.Body.String())
	}
	body3 := res3.Body.String()
	for _, want := range []string{"au_mutual_funds", "2017-06-23", "2029-06-30"} {
		if !strings.Contains(body3, want) {
			t.Fatalf("expected %s in ARN-124591 search response, got: %s", want, body3)
		}
	}

	// 4. search_wealth_and_insurance_kb("Parag Parikh PPFAS") -> returns au_mutual_funds with AMC completeness guardrail
	res4 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/search?q=Parag+Parikh+PPFAS", "", nil)
	if res4.Code != http.StatusOK {
		t.Fatalf("expected 200 for Parag Parikh PPFAS search, got %d: %s", res4.Code, res4.Body.String())
	}
	body4 := res4.Body.String()
	for _, want := range []string{"au_mutual_funds", `"is_complete_list":false`, `"total_count_claimed":38`} {
		if !strings.Contains(body4, want) {
			t.Fatalf("expected %s in Parag Parikh PPFAS search response, got: %s", want, body4)
		}
	}

	// 5. search_wealth_and_insurance_kb("CAMS KRA") -> returns au_mutual_funds eligibility KRA list
	res5 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/search?q=CAMS+KRA", "", nil)
	if res5.Code != http.StatusOK {
		t.Fatalf("expected 200 for CAMS KRA search, got %d: %s", res5.Code, res5.Body.String())
	}
	if !strings.Contains(res5.Body.String(), "au_mutual_funds") || !strings.Contains(res5.Body.String(), "CAMS KRA") {
		t.Fatalf("expected au_mutual_funds + CAMS KRA, got: %s", res5.Body.String())
	}

	// 6. search_wealth_and_insurance_kb("IRDAI suspicious calls") -> returns au_health_insurance regulatory disclaimer
	res6 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/search?q=IRDAI+suspicious+calls", "", nil)
	if res6.Code != http.StatusOK {
		t.Fatalf("expected 200 for IRDAI suspicious calls search, got %d: %s", res6.Code, res6.Body.String())
	}
	if !strings.Contains(res6.Body.String(), "au_health_insurance") || !strings.Contains(res6.Body.String(), "IRDAI") {
		t.Fatalf("expected au_health_insurance + IRDAI disclaimer, got: %s", res6.Body.String())
	}

	// 7. search_wealth_and_insurance_kb("Term Plan vs Savings Plan") -> au_life_insurance ranked #1 with 4 sub_plans
	res7 := doJSON(t, h, http.MethodGet, "/api/v1/wealth/search?q=Term+Plan+vs+Savings+Plan", "", nil)
	if res7.Code != http.StatusOK {
		t.Fatalf("expected 200 for Term Plan vs Savings Plan search, got %d: %s", res7.Code, res7.Body.String())
	}
	var s7 struct {
		Data []models.WealthSearchResult `json:"data"`
	}
	if err := json.Unmarshal(res7.Body.Bytes(), &s7); err != nil {
		t.Fatalf("decode search7: %v", err)
	}
	if len(s7.Data) == 0 || s7.Data[0].ID != "au_life_insurance" {
		t.Fatalf("expected au_life_insurance as #1 result, got: %s", res7.Body.String())
	}
	for _, want := range []string{"life_savings_plan", "life_investment_plan", "life_health_plan", "life_term_plan"} {
		if !strings.Contains(string(s7.Data[0].Payload), want) {
			t.Fatalf("expected sub_plan %s in au_life_insurance payload", want)
		}
	}
}

func openOrSeedWealthTestDB(t *testing.T) *sql.DB {
	t.Helper()
	realPath := filepath.Join("..", "..", "data", "wealth_kb.db")
	if _, err := os.Stat(realPath); err == nil {
		conn, err := db.ConnectAssetsPath(realPath)
		if err != nil {
			t.Fatalf("connect wealth test db: %v", err)
		}
		return conn
	}

	tmpPath := filepath.Join(t.TempDir(), "wealth_fixture.db")
	conn, err := db.ConnectPath(tmpPath)
	if err != nil {
		t.Fatalf("create fixture wealth db: %v", err)
	}
	if err := db.InitWealthSchema(conn); err != nil {
		t.Fatalf("init fixture wealth schema: %v", err)
	}
	fixtureSQL := `
	INSERT INTO wealth_insurance_products VALUES
	('au_mutual_funds','mutual_funds','AU Mutual Funds','{"id":"au_mutual_funds","name":"AU Mutual Funds","category":"mutual_funds","partner_amcs":{"total_count_claimed":38,"listed_names":["Parag Parikh (PPFAS) Mutual Fund"],"is_complete_list":false},"eligibility":{"kyc_verification_agencies":["CAMS KRA","CVL KRA"]},"regulatory_and_disclosures":{"arn_number":"ARN-124591","arn_initial_registration_date":"2017-06-23","arn_validity_date":"2029-06-30"}}'),
	('au_3_in_1_account','3_in_1_account','AU 3-in-1 Account','{"id":"au_3_in_1_account","name":"AU 3-in-1 Account","category":"3_in_1_account","account_opening_fee_inr":0,"included_components":[{"component":"Savings Account"},{"component":"Trading Account"},{"component":"Demat Account"}],"key_usp":"Earns savings interest until trade execution","support_and_advisory":["Research 360 App"],"application_steps":["1. AU 0101 App","2. KYC","3. Verify","4. Trade"]}'),
	('au_life_insurance','life_insurance','AU Life Insurance','{"id":"au_life_insurance","name":"AU Life Insurance","category":"life_insurance","sub_plans":[{"id":"life_savings_plan","name":"Savings Plans"},{"id":"life_investment_plan","name":"Investment Plans"},{"id":"life_health_plan","name":"Health Plans"},{"id":"life_term_plan","name":"Term Plans"}]}'),
	('au_health_insurance','health_insurance','AU Health Insurance','{"id":"au_health_insurance","name":"AU Health Insurance","category":"health_insurance","sub_plans":[{"id":"health_top_up_plan","name":"Top-Up / Super Top-Up Plans"}],"regulatory_and_disclosures":{"disclosures":["IRDAI suspicious calls warning"]}}');
	INSERT INTO wealth_insurance_sub_plans VALUES ('health_top_up_plan','au_health_insurance','Top-Up / Super Top-Up Plans');
	INSERT INTO wealth_insurance_fts VALUES
		('au_mutual_funds','AU Mutual Funds','','ARN-124591 2017-06-23 2029-06-30 Parag Parikh PPFAS Mutual Fund CAMS KRA'),
		('au_3_in_1_account','AU 3-in-1 Account','','Savings Account Trading Account Demat Account Research 360 AU 0101'),
		('au_life_insurance','AU Life Insurance','Savings Plans | Investment Plans | Health Plans | Term Plans','Term Plans Savings Plans protection returns profile'),
		('au_health_insurance','AU Health Insurance','Top-Up / Super Top-Up Plans','IRDAI suspicious calls regarding insurance offers');
	`
	if _, err := conn.Exec(fixtureSQL); err != nil {
		t.Fatalf("seed fixture wealth db: %v", err)
	}
	if _, err := conn.Exec(`PRAGMA journal_mode = DELETE; VACUUM;`); err != nil {
		t.Fatalf("vacuum fixture wealth db: %v", err)
	}
	_ = conn.Close()

	roConn, err := db.ConnectAssetsPath(tmpPath)
	if err != nil {
		t.Fatalf("reopen fixture wealth db ro: %v", err)
	}
	return roConn
}
