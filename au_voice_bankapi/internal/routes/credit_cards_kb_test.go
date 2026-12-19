package routes_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCreditCardKBEndpoints(t *testing.T) {
	h := setupTestServer(t)

	// 1. Existing rates endpoint must keep working for Laksya as-is
	res := doJSON(t, h, http.MethodGet, "/api/v1/rates/credit-cards?name=laksya", "", nil)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "AU Laksya Credit Card") {
		t.Fatalf("rates endpoint failed for laksya: %d %s", res.Code, res.Body.String())
	}

	// 2. Full details endpoint across aliases
	for _, alias := range []string{"laksya", "lakshay", "lakshya", "AU Laksya Credit Card"} {
		res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/details?name="+url.QueryEscape(alias), "", nil)
		if res.Code != http.StatusOK {
			t.Fatalf("details failed for alias %q: %d %s", alias, res.Code, res.Body.String())
		}
		var env struct {
			Success bool `json:"success"`
			Data    struct {
				CardID       int64                  `json:"card_id"`
				CardName     string                 `json:"card_name"`
				CardNameNorm string                 `json:"card_name_norm"`
				Aliases      string                 `json:"aliases"`
				Details      map[string]any         `json:"details"`
			} `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode details for %q: %v", alias, err)
		}
		if !env.Success || env.Data.CardID != 25 || env.Data.CardName != "AU Laksya Credit Card" {
			t.Fatalf("unexpected details metadata for %q: %+v", alias, env.Data)
		}
		for _, reqKey := range []string{"eligibility", "fees", "welcome", "rewards", "lounge", "emi", "features", "insurance", "faq"} {
			if _, ok := env.Data.Details[reqKey]; !ok {
				t.Fatalf("missing section %q in full details for %q", reqKey, alias)
			}
		}
	}

	// 3. Slice each section individually (including "faqs" alias)
	sectionExpectations := map[string]string{
		"eligibility": "65",
		"fees":        "Schedule-of-Charges-CC.pdf",
		"welcome":     "4000",
		"rewards":     "1,000",
		"lounge":      "50000",
		"emi":         "Xpress EMI",
		"features":    "BOGO",
		"insurance":   "Credit Shield",
		"faq":         "Joining fee",
		"faqs":        "Annual fee",
	}
	for sec, expected := range sectionExpectations {
		res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/details?name=lakshay&section="+sec, "", nil)
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), expected) {
			t.Fatalf("section %q expected %q in body, got %d %s", sec, expected, res.Code, res.Body.String())
		}
	}

	// 4. Error handling on details endpoint
	if res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/details", "", nil); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when name omitted, got %d", res.Code)
	}
	if res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/details?name=laksya&section=bogus", "", nil); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid section, got %d", res.Code)
	}
	if res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/details?name=nonexistent_card_xyz", "", nil); res.Code != http.StatusNotFound {
		t.Fatalf("expected 404 on unknown card, got %d", res.Code)
	}

	// 5. FTS5 search across features, rewards, eligibility, and FAQs
	searchCases := []struct {
		query   string
		expects string
	}{
		{"lounge 50000", "AU Laksya Credit Card"},
		{"Xpress EMI 2000", "Xpress EMI"},
		{"Grocery 1000", "Departmental"},
		{"Credit Shield", "Device Protection Plan"},
		{"Schedule-of-Charges-CC.pdf", "200000"},
		{"BOGO movie", "15%"},
		{"Resident Indian Salaried 21", "60"},
	}
	for _, tc := range searchCases {
		res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/search?q="+url.QueryEscape(tc.query), "", nil)
		if res.Code != http.StatusOK {
			t.Fatalf("search %q failed: %d %s", tc.query, res.Code, res.Body.String())
		}
		var env struct {
			Success bool             `json:"success"`
			Data    []map[string]any `json:"data"`
		}
		if err := json.Unmarshal(res.Body.Bytes(), &env); err != nil {
			t.Fatalf("decode search %q: %v", tc.query, err)
		}
		if !env.Success || len(env.Data) == 0 || !strings.Contains(res.Body.String(), tc.expects) {
			t.Fatalf("search %q expected %q, got %s", tc.query, tc.expects, res.Body.String())
		}
	}

	if res := doJSON(t, h, http.MethodGet, "/api/v1/credit-cards/search", "", nil); res.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when q omitted, got %d", res.Code)
	}
}
