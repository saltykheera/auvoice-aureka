package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
)

// InitCreditCardKBSchema creates credit_card_kb and credit_card_kb_fts inside rate_at_glance.db.
func InitCreditCardKBSchema(conn *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS credit_card_kb (
		card_id INTEGER PRIMARY KEY REFERENCES credit_cards(id),
		card_name TEXT NOT NULL,
		card_name_norm TEXT NOT NULL,
		aliases TEXT NOT NULL DEFAULT '',
		payload TEXT NOT NULL CHECK (json_valid(payload)),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	);

	CREATE INDEX IF NOT EXISTS idx_credit_card_kb_norm
		ON credit_card_kb(card_name_norm);

	CREATE VIRTUAL TABLE IF NOT EXISTS credit_card_kb_fts USING fts5(
		card_id UNINDEXED,
		card_name,
		aliases,
		eligibility_text,
		fees_text,
		features_text,
		rewards_text,
		faq_text,
		tokenize = 'porter unicode61'
	);
	`
	_, err := conn.Exec(schema)
	return err
}

type CreditCardKBSeed struct {
	CardID       int64
	CardName     string
	CardNameNorm string
	Aliases      string
	Payload      map[string]any
}

// SeedLaksyaCreditCardKB ensures AU Laksya Credit Card (id=25) exists in credit_cards + product_search_fts,
// and upserts its structured knowledge base entry into credit_card_kb + credit_card_kb_fts.
func SeedLaksyaCreditCardKB(conn *sql.DB) error {
	laksya := CreditCardKBSeed{
		CardID:       25,
		CardName:     "AU Laksya Credit Card",
		CardNameNorm: "laksya",
		Aliases:      "laksya lakshay lakshya AU Laksya Credit Card AU Lakshay Credit Card AU Lakshya Credit Card",
		Payload: map[string]any{
			"eligibility": map[string]any{
				"indicative_note":           "Indicative; AU Small Finance Bank reserves the right to approve or decline.",
				"residency":                 "Resident Indian",
				"primary_age_salaried":      "21 years to 60 years",
				"primary_age_self_employed": "25 years to 65 years",
				"add_on_age":                "Over 18 years",
			},
			"fees": map[string]any{
				"joining_fee_inr":             1000,
				"joining_fee_note":            "₹1,000 + GST (charged on card activation)",
				"joining_fee_waiver":          "No joining fee waiver available (comes with Welcome Benefit choice)",
				"annual_fee_inr":              1000,
				"annual_fee_note":             "₹1,000 + applicable taxes / GST (charged every year on completion of card anniversary if spend criteria is not met)",
				"annual_fee_waiver_spend_inr": 200000,
				"annual_fee_waiver_note":      "Waived from 2nd year onwards on ₹2,00,000 or more retail spends in the previous card anniversary year (issuance/anniversary date + 364 days, e.g. 27 April 2026 -> 27 April 2027)",
				"add_on_card_fee":             "Lifetime-free add-on card",
				"kfs_url":                     "https://www.au.bank.in/pdf/credit-card/Schedule-of-Charges-CC.pdf",
			},
			"welcome": map[string]any{
				"summary":             "Choice of 4,000 Bonus Reward Points or ₹1,000 Brand Voucher on successful card activation and 1st transaction within 30 days of card issuance.",
				"bonus_reward_points": 4000,
				"brand_voucher_inr":   1000,
				"condition":           "Successful card activation and 1st transaction within 30 days of card issuance",
			},
			"rewards": map[string]any{
				"program_name": "AU Rewardz",
				"accelerated": map[string]any{
					"points_per_100_inr": 5,
					"categories":         []string{"Grocery", "Departmental Stores", "Contactless (Tap & Pay)"},
					"grocery_dept_cap":   "Maximum 1,000 Reward Points per statement cycle on Grocery & Departmental Stores",
					"contactless_cap":    "No maximum cap on Contactless/Tap & Pay transactions",
				},
				"other_retail": map[string]any{
					"points_per_100_inr": 2,
					"categories":         []string{"Other retail spends"},
				},
				"utility_insurance_telecom": map[string]any{
					"points_per_100_inr": 1,
					"categories":         []string{"Insurance", "Utility", "Telecom"},
				},
				"exclusions": map[string]any{
					"points_per_100_inr": 0,
					"categories":         []string{"Cash", "Rent", "Education & Govt", "EMI", "Fuel", "BBPS", "Transportation", "Quasi Cash"},
				},
			},
			"lounge": map[string]any{
				"domestic_visits_per_year":           8,
				"quarterly_limit":                    2,
				"spend_requirement_prev_quarter_inr": 50000,
				"notes":                              "8 complimentary Domestic Airport Lounge visits per year (2 per quarter), subject to spending ₹50,000 in the previous quarter.",
			},
			"emi": map[string]any{
				"xpress_emi_min_amount_inr":     2000,
				"xpress_emi_processing_fee_inr": 0,
				"club_transactions_min_count":   20,
				"supports_eazy_emi":             true,
				"supports_merchant_emi":         true,
				"notes":                         "Zero processing fee on converting eligible transactions >= ₹2,000 into Xpress EMI. Can club 20 or more billed or unbilled transactions for conversion into EMI. Also supports Eazy EMI conversion and ongoing Merchant EMI offers.",
			},
			"features": map[string]any{
				"fuel_surcharge_waiver": "1% surcharge waiver on fuel spends of ₹400–₹5,000 across India (maximum ₹150 per statement cycle).",
				"contactless_payments":  "Tap & Pay up to ₹5,000 without PIN on POS (earns 5 Reward Points per ₹100).",
				"partner_privileges":    "Flat 15% off at partner merchants and Buy-One-Get-One (BOGO) movie tickets every month.",
			},
			"insurance": map[string]any{
				"benefits": []string{
					"Insurance Coverage",
					"Card Liability Cover",
					"Credit Shield",
					"Device Protection Plan",
				},
			},
			"faq": []map[string]string{
				{
					"topic":    "Insurance & protection benefits",
					"question": "What insurance and protection benefits are included with AU Laksya Credit Card?",
					"answer":   "Insurance Coverage, Card Liability Cover, Credit Shield, and Device Protection Plan.",
				},
				{
					"topic":    "Fuel surcharge waiver",
					"question": "What is the fuel surcharge waiver on AU Laksya Credit Card?",
					"answer":   "1% waiver on ₹400–₹5,000 fuel spends across India, up to ₹150 per statement cycle.",
				},
				{
					"topic":    "EMI benefits",
					"question": "What EMI conversion benefits does AU Laksya Credit Card offer?",
					"answer":   "Zero processing fee on Xpress EMI for eligible transactions >= ₹2,000, ability to club 20+ billed/unbilled transactions into EMI, plus Eazy EMI conversion and ongoing Merchant EMI offers.",
				},
				{
					"topic":    "Airport lounge access",
					"question": "How does complimentary airport lounge access work on AU Laksya Credit Card?",
					"answer":   "8 complimentary domestic airport lounge visits per year (2 per quarter), subject to spending ₹50,000 in the previous quarter.",
				},
				{
					"topic":    "Reward points on other categories",
					"question": "How many reward points do I earn on regular, utility, and excluded categories?",
					"answer":   "2 Reward Points per ₹100 on other retail spends; 1 Reward Point per ₹100 on insurance, utility, and telecom; 0 points on Cash, Rent, Education & Govt, EMI, Fuel, BBPS, Transportation, and Quasi Cash transactions.",
				},
				{
					"topic":    "Accelerated reward points",
					"question": "Which categories earn accelerated reward points on AU Laksya Credit Card?",
					"answer":   "5 Reward Points per ₹100 on Grocery & Departmental Stores (capped at 1,000 Reward Points per statement cycle) and Contactless/Tap & Pay transactions (uncapped).",
				},
				{
					"topic":    "Welcome benefit",
					"question": "What is the welcome benefit on AU Laksya Credit Card?",
					"answer":   "Choice of 4,000 Bonus Reward Points or ₹1,000 Brand Voucher on successful card activation and 1st transaction within 30 days of card issuance.",
				},
				{
					"topic":    "Annual fee & waiver",
					"question": "What is the annual fee and how can it be waived on AU Laksya Credit Card?",
					"answer":   "₹1,000 + applicable taxes/GST, waived from the 2nd year onwards on ₹2,00,000+ retail spends in the previous card anniversary year (issuance/anniversary date + 364 days, e.g., 27 April 2026 to 27 April 2027).",
				},
				{
					"topic":    "Joining fee & waiver",
					"question": "Is there a joining fee or joining fee waiver on AU Laksya Credit Card?",
					"answer":   "₹1,000 + GST charged on card activation; no joining fee waiver is available (comes with the Welcome Benefit choice).",
				},
			},
		},
	}

	payloadBytes, err := json.Marshal(laksya.Payload)
	if err != nil {
		return fmt.Errorf("marshal laksya payload: %w", err)
	}

	tx, err := conn.Begin()
	if err != nil {
		return fmt.Errorf("begin cc kb seed tx: %w", err)
	}
	defer tx.Rollback()

	// Ensure credit_cards row id=25 exists (matches EC2 rate_at_glance.db).
	_, err = tx.Exec(`
		INSERT OR IGNORE INTO credit_cards (
			id, doc_id, card_name, card_name_norm, fee_frequency, base_fee_inr,
			plus_applicable_taxes, fee_raw_text, forex_markup_pct,
			revolving_rate_monthly, revolving_rate_annual, cash_advance_waived, source_page
		) VALUES (
			25, 1, 'AU Laksya Credit Card', 'laksya', 'ANNUAL', 1000.0,
			1, 'Annual/Joining Fee - Rs. 1,000 + applicable taxes (2nd year onwards waived on Rs. 2,00,000 retail spends in previous card anniversary year; no joining fee waiver)',
			NULL, 3.75, 45.0, 0, 5
		)`)
	if err != nil {
		return fmt.Errorf("ensure credit_cards id=25: %w", err)
	}

	var ftsCount int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM product_search_fts WHERE entity_type='CREDIT_CARD' AND entity_id=25`).Scan(&ftsCount); err != nil {
		return fmt.Errorf("check product_search_fts id=25: %w", err)
	}
	if ftsCount == 0 {
		if _, err := tx.Exec(
			`INSERT INTO product_search_fts(entity_type, entity_id, canonical_name, aliases) VALUES ('CREDIT_CARD', 25, ?, ?)`,
			laksya.CardName, laksya.Aliases,
		); err != nil {
			return fmt.Errorf("insert product_search_fts id=25: %w", err)
		}
	}

	_, err = tx.Exec(`
		INSERT INTO credit_card_kb (card_id, card_name, card_name_norm, aliases, payload, updated_at)
		VALUES (?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
		ON CONFLICT(card_id) DO UPDATE SET
			card_name = excluded.card_name,
			card_name_norm = excluded.card_name_norm,
			aliases = excluded.aliases,
			payload = excluded.payload,
			updated_at = excluded.updated_at`,
		laksya.CardID, laksya.CardName, laksya.CardNameNorm, laksya.Aliases, string(payloadBytes),
	)
	if err != nil {
		return fmt.Errorf("upsert credit_card_kb: %w", err)
	}

	if _, err := tx.Exec(`DELETE FROM credit_card_kb_fts WHERE card_id = ?`, laksya.CardID); err != nil {
		return fmt.Errorf("delete old credit_card_kb_fts: %w", err)
	}

	eligibilityText := joinTextParts(laksya.Payload["eligibility"])
	feesText := joinTextParts(laksya.Payload["fees"])
	featuresText := strings.Join([]string{
		joinTextParts(laksya.Payload["welcome"]),
		joinTextParts(laksya.Payload["lounge"]),
		joinTextParts(laksya.Payload["emi"]),
		joinTextParts(laksya.Payload["features"]),
		joinTextParts(laksya.Payload["insurance"]),
	}, " | ")
	rewardsText := joinTextParts(laksya.Payload["rewards"])
	faqText := joinTextParts(laksya.Payload["faq"])

	if _, err := tx.Exec(`
		INSERT INTO credit_card_kb_fts (
			card_id, card_name, aliases, eligibility_text, fees_text, features_text, rewards_text, faq_text
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		laksya.CardID, laksya.CardName, laksya.Aliases,
		eligibilityText, feesText, featuresText, rewardsText, faqText,
	); err != nil {
		return fmt.Errorf("insert credit_card_kb_fts: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit cc kb seed tx: %w", err)
	}

	if _, err := conn.Exec(`INSERT INTO credit_card_kb_fts(credit_card_kb_fts) VALUES('optimize');`); err != nil {
		return fmt.Errorf("optimize credit_card_kb_fts: %w", err)
	}
	return nil
}
