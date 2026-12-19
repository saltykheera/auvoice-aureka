package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// ConnectWealth opens the read-only Wealth & Insurance KB database in immutable read-only mode.
func ConnectWealth() (*sql.DB, error) {
	if dbPath := os.Getenv("WEALTH_SQLITE_PATH"); dbPath != "" {
		return ConnectAssetsPath(dbPath)
	}
	for _, candidate := range []string{"wealth_kb.db", "data/wealth_kb.db"} {
		if _, err := os.Stat(candidate); err == nil {
			return ConnectAssetsPath(candidate)
		}
	}
	return nil, fmt.Errorf("wealth kb database not found (tried wealth_kb.db and data/wealth_kb.db)")
}

// InitWealthSchema creates wealth_insurance_products, wealth_insurance_sub_plans,
// and wealth_insurance_fts (porter unicode61).
func InitWealthSchema(conn *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS wealth_insurance_products (
		id TEXT PRIMARY KEY,
		category TEXT NOT NULL,
		name TEXT NOT NULL,
		payload TEXT NOT NULL CHECK (json_valid(payload))
	);

	CREATE TABLE IF NOT EXISTS wealth_insurance_sub_plans (
		sub_id TEXT PRIMARY KEY,
		parent_id TEXT NOT NULL REFERENCES wealth_insurance_products(id),
		name TEXT NOT NULL
	);

	CREATE VIRTUAL TABLE IF NOT EXISTS wealth_insurance_fts USING fts5(
		id UNINDEXED,
		name,
		sub_plan_names,
		searchable_text,
		tokenize = 'porter unicode61'
	);
	`
	_, err := conn.Exec(schema)
	return err
}

// WealthSeedStats reports rows populated into wealth_kb.db.
type WealthSeedStats struct {
	Products   int
	SubPlans   int
	FTSIndexed int
}

type wealthCatalogFile struct {
	Products []json.RawMessage `json:"products"`
}

// SeedWealthFromJSON rebuilds wealth_insurance_products, wealth_insurance_sub_plans, and wealth_insurance_fts
// in a single transaction, then optimizes FTS5, sets DELETE journal mode, and VACUUMs.
func SeedWealthFromJSON(conn *sql.DB, jsonPath string) (WealthSeedStats, error) {
	var stats WealthSeedStats
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return stats, fmt.Errorf("read %s: %w", jsonPath, err)
	}

	var catalog wealthCatalogFile
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return stats, fmt.Errorf("parse %s: %w", jsonPath, err)
	}
	if len(catalog.Products) == 0 {
		return stats, fmt.Errorf("no products found in %s", jsonPath)
	}

	tx, err := conn.Begin()
	if err != nil {
		return stats, fmt.Errorf("begin wealth seed tx: %w", err)
	}
	defer tx.Rollback()

	for _, tbl := range []string{"wealth_insurance_fts", "wealth_insurance_sub_plans", "wealth_insurance_products"} {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return stats, fmt.Errorf("clear %s: %w", tbl, err)
		}
	}

	prodStmt, err := tx.Prepare(`INSERT INTO wealth_insurance_products (id, category, name, payload) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare wealth_insurance_products insert: %w", err)
	}
	defer prodStmt.Close()

	subStmt, err := tx.Prepare(`INSERT INTO wealth_insurance_sub_plans (sub_id, parent_id, name) VALUES (?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare wealth_insurance_sub_plans insert: %w", err)
	}
	defer subStmt.Close()

	ftsStmt, err := tx.Prepare(`INSERT INTO wealth_insurance_fts (id, name, sub_plan_names, searchable_text) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare wealth_insurance_fts insert: %w", err)
	}
	defer ftsStmt.Close()

	for _, prodRaw := range catalog.Products {
		var p map[string]any
		if err := json.Unmarshal(prodRaw, &p); err != nil {
			return stats, fmt.Errorf("unmarshal wealth product: %w", err)
		}
		id := stringVal(p["id"])
		cat := stringVal(p["category"])
		name := stringVal(p["name"])
		if id == "" || cat == "" || name == "" {
			return stats, fmt.Errorf("wealth product missing id, category, or name")
		}

		if _, err := prodStmt.Exec(id, cat, name, string(prodRaw)); err != nil {
			return stats, fmt.Errorf("insert wealth product %s: %w", id, err)
		}
		stats.Products++

		var subNames []string
		var subSearch []string
		if subs, ok := p["sub_plans"].([]any); ok {
			for _, item := range subs {
				subMap, ok := item.(map[string]any)
				if !ok {
					continue
				}
				subID := stringVal(subMap["id"])
				subName := stringVal(subMap["name"])
				if _, err := subStmt.Exec(subID, id, subName); err != nil {
					return stats, fmt.Errorf("insert sub_plan %s: %w", subID, err)
				}
				stats.SubPlans++
				if subName != "" {
					subNames = append(subNames, subName)
				}
				subSearch = append(subSearch, joinTextParts(
					subMap["name"],
					subMap["purpose"],
					subMap["primary_objective"],
					subMap["returns_profile"],
					subMap["protection_profile"],
					subMap["key_benefits"],
					subMap["suitable_for"],
				))
			}
		}

		var partnerAMCs string
		if amcs, ok := p["partner_amcs"].(map[string]any); ok {
			partnerAMCs = joinTextParts(amcs["listed_names"])
		}

		searchable := strings.Join([]string{
			joinTextParts(
				p["overview"],
				p["key_usp"],
				p["key_benefits"],
				p["included_components"],
				p["fund_categories"],
				p["asset_classes_supported"],
			),
			partnerAMCs,
			joinTextParts(
				p["eligibility"],
				p["documents_required"],
				p["application_steps"],
				p["support_and_advisory"],
				p["buying_considerations"],
				p["regulatory_and_disclosures"],
				p["ideal_customer_profile"],
			),
			strings.Join(subSearch, " "),
		}, " ")

		if _, err := ftsStmt.Exec(id, name, strings.Join(subNames, " | "), searchable); err != nil {
			return stats, fmt.Errorf("insert wealth_insurance_fts %s: %w", id, err)
		}
		stats.FTSIndexed++
	}

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("commit wealth seed tx: %w", err)
	}

	if _, err := conn.Exec(`INSERT INTO wealth_insurance_fts(wealth_insurance_fts) VALUES('optimize');`); err != nil {
		return stats, fmt.Errorf("optimize wealth fts5: %w", err)
	}
	if _, err := conn.Exec(`PRAGMA journal_mode = DELETE; VACUUM;`); err != nil {
		return stats, fmt.Errorf("vacuum wealth db: %w", err)
	}
	return stats, nil
}
