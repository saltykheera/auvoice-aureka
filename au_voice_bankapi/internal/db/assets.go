package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// ConnectAssets opens the read-only Assets (Loans) KB database in immutable read-only mode.
func ConnectAssets() (*sql.DB, error) {
	if dbPath := os.Getenv("ASSETS_SQLITE_PATH"); dbPath != "" {
		return ConnectAssetsPath(dbPath)
	}
	for _, candidate := range []string{"assets_kb.db", "data/assets_kb.db"} {
		if _, err := os.Stat(candidate); err == nil {
			return ConnectAssetsPath(candidate)
		}
	}
	return nil, fmt.Errorf("assets kb database not found (tried assets_kb.db and data/assets_kb.db)")
}

// ConnectAssetsPath opens an existing assets_kb.db using file:<path>?mode=ro&immutable=1.
func ConnectAssetsPath(dbPath string) (*sql.DB, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("stat assets sqlite %s: %w", dbPath, err)
	}
	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, fmt.Errorf("abs path %s: %w", dbPath, err)
	}

	u := &url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(absPath),
		RawQuery: "mode=ro&immutable=1",
	}
	conn, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, fmt.Errorf("open assets sqlite: %w", err)
	}
	if _, err := conn.Exec(`PRAGMA temp_store = MEMORY;`); err != nil {
		conn.Close()
		return nil, fmt.Errorf("configure assets sqlite pragmas: %w", err)
	}
	return conn, nil
}

// InitAssetsSchema creates loan_products (with virtual generated columns + indexes),
// loan_sub_products, and loan_products_fts (porter unicode61).
func InitAssetsSchema(conn *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS loan_products (
		id TEXT PRIMARY KEY,
		category TEXT NOT NULL,
		name TEXT NOT NULL,
		payload TEXT NOT NULL CHECK (json_valid(payload)),
		collateral_required TEXT GENERATED ALWAYS AS (json_extract(payload, '$.collateral.required')) VIRTUAL,
		collateral_free_max_inr REAL GENERATED ALWAYS AS (json_extract(payload, '$.collateral.collateral_free_max_inr')) VIRTUAL,
		min_amount_inr REAL GENERATED ALWAYS AS (json_extract(payload, '$.loan_terms.min_amount_inr')) VIRTUAL,
		max_amount_inr REAL GENERATED ALWAYS AS (json_extract(payload, '$.loan_terms.max_amount_inr')) VIRTUAL,
		min_age_years INTEGER GENERATED ALWAYS AS (json_extract(payload, '$.eligibility.min_age_years')) VIRTUAL,
		max_age_years INTEGER GENERATED ALWAYS AS (json_extract(payload, '$.eligibility.max_age_years')) VIRTUAL,
		no_credit_history_ok INTEGER GENERATED ALWAYS AS (json_extract(payload, '$.eligibility.no_credit_history_eligible')) VIRTUAL,
		no_income_proof_max_inr REAL GENERATED ALWAYS AS (json_extract(payload, '$.eligibility.no_income_proof_max_inr')) VIRTUAL
	);

	CREATE INDEX IF NOT EXISTS idx_loan_products_category ON loan_products(category);
	CREATE INDEX IF NOT EXISTS idx_loan_products_collateral ON loan_products(collateral_required);
	CREATE INDEX IF NOT EXISTS idx_loan_products_no_credit ON loan_products(no_credit_history_ok);
	CREATE INDEX IF NOT EXISTS idx_loan_products_no_income ON loan_products(no_income_proof_max_inr);

	CREATE TABLE IF NOT EXISTS loan_sub_products (
		sub_id TEXT PRIMARY KEY,
		parent_id TEXT NOT NULL REFERENCES loan_products(id),
		name TEXT NOT NULL,
		collateral_required TEXT
	);

	CREATE VIRTUAL TABLE IF NOT EXISTS loan_products_fts USING fts5(
		id UNINDEXED,
		name,
		sub_product_names,
		searchable_text,
		tokenize = 'porter unicode61'
	);
	`
	_, err := conn.Exec(schema)
	return err
}

// AssetsSeedStats reports rows populated into assets_kb.db.
type AssetsSeedStats struct {
	LoanProducts int
	SubProducts  int
	FTSIndexed   int
}

type assetsCatalogFile struct {
	LoanProducts []json.RawMessage `json:"loan_products"`
}

// SeedAssetsFromJSON rebuilds loan_products, loan_sub_products, and loan_products_fts
// inside a single transaction, then optimizes FTS5, sets DELETE journal mode, and VACUUMs.
func SeedAssetsFromJSON(conn *sql.DB, jsonPath string) (AssetsSeedStats, error) {
	var stats AssetsSeedStats
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return stats, fmt.Errorf("read %s: %w", jsonPath, err)
	}

	var catalog assetsCatalogFile
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return stats, fmt.Errorf("parse %s: %w", jsonPath, err)
	}
	if len(catalog.LoanProducts) == 0 {
		return stats, fmt.Errorf("no loan_products found in %s", jsonPath)
	}

	tx, err := conn.Begin()
	if err != nil {
		return stats, fmt.Errorf("begin assets seed tx: %w", err)
	}
	defer tx.Rollback()

	for _, tbl := range []string{"loan_products_fts", "loan_sub_products", "loan_products"} {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return stats, fmt.Errorf("clear %s: %w", tbl, err)
		}
	}

	prodStmt, err := tx.Prepare(`INSERT INTO loan_products (id, category, name, payload) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare loan_products insert: %w", err)
	}
	defer prodStmt.Close()

	subStmt, err := tx.Prepare(`INSERT INTO loan_sub_products (sub_id, parent_id, name, collateral_required) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare loan_sub_products insert: %w", err)
	}
	defer subStmt.Close()

	ftsStmt, err := tx.Prepare(`INSERT INTO loan_products_fts (id, name, sub_product_names, searchable_text) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare loan_products_fts insert: %w", err)
	}
	defer ftsStmt.Close()

	for _, prodRaw := range catalog.LoanProducts {
		var p map[string]any
		if err := json.Unmarshal(prodRaw, &p); err != nil {
			return stats, fmt.Errorf("unmarshal loan product: %w", err)
		}
		id := stringVal(p["id"])
		cat := stringVal(p["category"])
		name := stringVal(p["name"])
		if id == "" || cat == "" || name == "" {
			return stats, fmt.Errorf("loan product missing id, category, or name")
		}

		if _, err := prodStmt.Exec(id, cat, name, string(prodRaw)); err != nil {
			return stats, fmt.Errorf("insert loan_product %s: %w", id, err)
		}
		stats.LoanProducts++

		var subNames []string
		var subSearch []string
		if subs, ok := p["sub_products"].([]any); ok {
			for _, item := range subs {
				subMap, ok := item.(map[string]any)
				if !ok {
					continue
				}
				subID := stringVal(subMap["id"])
				subName := stringVal(subMap["name"])
				var subCol any
				if s := stringVal(subMap["collateral_required"]); s != "" {
					subCol = s
				}
				if _, err := subStmt.Exec(subID, id, subName, subCol); err != nil {
					return stats, fmt.Errorf("insert sub_product %s: %w", subID, err)
				}
				stats.SubProducts++
				if subName != "" {
					subNames = append(subNames, subName)
				}
				subSearch = append(subSearch, joinTextParts(
					subMap["name"],
					subMap["description"],
					subMap["key_features"],
					subMap["suitable_for"],
				))
			}
		}

		var segText, rulesText string
		if elig, ok := p["eligibility"].(map[string]any); ok {
			segText = joinTextParts(elig["customer_segments"])
			rulesText = joinTextParts(elig["rules"])
		}

		var faqParts []string
		if faqs, ok := p["faqs"].([]any); ok {
			for _, f := range faqs {
				if fm, ok := f.(map[string]any); ok {
					faqParts = append(faqParts, stringVal(fm["question"]), stringVal(fm["answer"]))
				}
			}
		}

		var colText string
		if col, ok := p["collateral"].(map[string]any); ok {
			colText = joinTextParts(col["accepted_assets"], col["gold_purity_carats"], col["notes"])
			if ltv, ok := floatVal(col["ltv_max_pct"]); ok {
				colText += fmt.Sprintf(" LTV %.0f%%", ltv)
			}
		}

		searchable := strings.Join([]string{
			joinTextParts(p["overview"], p["purposes_covered"], p["key_benefits"]),
			segText,
			rulesText,
			joinTextParts(p["documents_required"], p["documents_on_closure"], p["best_suited_for"], p["important_considerations"]),
			colText,
			strings.Join(faqParts, " "),
			strings.Join(subSearch, " "),
		}, " ")

		if _, err := ftsStmt.Exec(id, name, strings.Join(subNames, " | "), searchable); err != nil {
			return stats, fmt.Errorf("insert loan_products_fts %s: %w", id, err)
		}
		stats.FTSIndexed++
	}

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("commit assets seed tx: %w", err)
	}

	if _, err := conn.Exec(`INSERT INTO loan_products_fts(loan_products_fts) VALUES('optimize');`); err != nil {
		return stats, fmt.Errorf("optimize fts5: %w", err)
	}
	// Ensure DELETE journal mode before VACUUM so immutable=1 readers never miss WAL frames.
	if _, err := conn.Exec(`PRAGMA journal_mode = DELETE; VACUUM;`); err != nil {
		return stats, fmt.Errorf("vacuum assets db: %w", err)
	}
	return stats, nil
}
