package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// ConnectKB opens the read-only CASA+TD Knowledge Base SQLite database (KB_SQLITE_PATH, casa_td_kb.db, or data/casa_td_kb.db).
func ConnectKB() (*sql.DB, error) {
	if dbPath := os.Getenv("KB_SQLITE_PATH"); dbPath != "" {
		return ConnectRatesPath(dbPath)
	}
	for _, candidate := range []string{"casa_td_kb.db", "data/casa_td_kb.db"} {
		if _, err := os.Stat(candidate); err == nil {
			return ConnectRatesPath(candidate)
		}
	}
	return nil, fmt.Errorf("kb database not found (tried casa_td_kb.db and data/casa_td_kb.db)")
}

// InitKBSchema creates the hybrid SQL + JSON + FTS5 tables inside casa_td_kb.db.
func InitKBSchema(conn *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS kb_metadata (
		key TEXT PRIMARY KEY,
		value_json TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS kb_products (
		id TEXT PRIMARY KEY,
		category TEXT NOT NULL,
		name TEXT NOT NULL,
		target_segment TEXT NOT NULL DEFAULT '',
		onboarding_status TEXT NOT NULL DEFAULT 'active',
		zero_balance INTEGER NOT NULL DEFAULT 0,
		balance_metric TEXT NOT NULL DEFAULT '',
		min_balance_inr INTEGER,
		max_rate_pct REAL,
		has_lounge INTEGER NOT NULL DEFAULT 0,
		has_cashback INTEGER NOT NULL DEFAULT 0,
		locker_discount_pct INTEGER,
		has_rm INTEGER NOT NULL DEFAULT 0,
		summary_text TEXT NOT NULL DEFAULT '',
		raw_json TEXT NOT NULL
	);

	CREATE INDEX IF NOT EXISTS idx_kb_products_cat_status
		ON kb_products(category, onboarding_status);

	CREATE INDEX IF NOT EXISTS idx_kb_products_filters
		ON kb_products(category, zero_balance, has_lounge, has_cashback, has_rm, min_balance_inr);

	CREATE TABLE IF NOT EXISTS kb_data_quality_flags (
		id TEXT PRIMARY KEY,
		severity TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT '',
		product_id TEXT,
		issue TEXT NOT NULL,
		resolution_applied TEXT NOT NULL
	);

	CREATE VIRTUAL TABLE IF NOT EXISTS kb_search_fts USING fts5(
		id UNINDEXED,
		category UNINDEXED,
		name,
		target_segment,
		summary_text,
		benefits_text,
		eligibility_text,
		faqs_text
	);
	`
	_, err := conn.Exec(schema)
	return err
}

// KBSeedStats reports how many products and flags were loaded into casa_td_kb.db.
type KBSeedStats struct {
	SavingsAccounts  int
	CurrentAccounts  int
	TermDeposits     int
	DataQualityFlags int
	FTSIndexed       int
}

type kbCatalogFile struct {
	Metadata                  json.RawMessage   `json:"metadata"`
	SavingsAccounts           []json.RawMessage `json:"savings_accounts"`
	TermDeposits              json.RawMessage   `json:"term_deposits"`
	CurrentAccounts           json.RawMessage   `json:"current_accounts"`
	ReferencedMissingProducts json.RawMessage   `json:"referenced_missing_products"`
	DataQualityFlags          []kbFlagInput     `json:"data_quality_flags"`
}

type kbFlagInput struct {
	ID                string  `json:"id"`
	Severity          string  `json:"severity"`
	Status            string  `json:"status"`
	ProductID         *string `json:"product_id"`
	Issue             string  `json:"issue"`
	ResolutionApplied string  `json:"resolution_applied"`
}

type kbSectionContainer struct {
	Products []json.RawMessage `json:"products"`
}

// SeedKBFromJSON reads catalog_combined.json read-only and populates casa_td_kb.db cleanly.
func SeedKBFromJSON(conn *sql.DB, jsonPath string) (KBSeedStats, error) {
	var stats KBSeedStats
	raw, err := os.ReadFile(jsonPath)
	if err != nil {
		return stats, fmt.Errorf("read %s: %w", jsonPath, err)
	}

	var catalog kbCatalogFile
	if err := json.Unmarshal(raw, &catalog); err != nil {
		return stats, fmt.Errorf("parse catalog json: %w", err)
	}

	var tdMetaMap map[string]any
	if err := json.Unmarshal(catalog.TermDeposits, &tdMetaMap); err != nil {
		return stats, fmt.Errorf("parse term_deposits: %w", err)
	}
	var tdContainer kbSectionContainer
	_ = json.Unmarshal(catalog.TermDeposits, &tdContainer)
	delete(tdMetaMap, "products")
	tdMetaJSON, _ := json.Marshal(tdMetaMap)

	var curMetaMap map[string]any
	if err := json.Unmarshal(catalog.CurrentAccounts, &curMetaMap); err != nil {
		return stats, fmt.Errorf("parse current_accounts: %w", err)
	}
	var curContainer kbSectionContainer
	_ = json.Unmarshal(catalog.CurrentAccounts, &curContainer)
	delete(curMetaMap, "products")
	curMetaJSON, _ := json.Marshal(curMetaMap)

	tx, err := conn.Begin()
	if err != nil {
		return stats, fmt.Errorf("begin kb seed tx: %w", err)
	}
	defer tx.Rollback()

	for _, tbl := range []string{"kb_search_fts", "kb_data_quality_flags", "kb_products", "kb_metadata"} {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return stats, fmt.Errorf("clear %s: %w", tbl, err)
		}
	}

	metaEntries := map[string]string{
		"metadata":                    string(catalog.Metadata),
		"term_deposits_meta":          string(tdMetaJSON),
		"current_accounts_meta":       string(curMetaJSON),
		"referenced_missing_products": string(catalog.ReferencedMissingProducts),
	}
	for k, v := range metaEntries {
		if _, err := tx.Exec(`INSERT INTO kb_metadata (key, value_json) VALUES (?, ?)`, k, v); err != nil {
			return stats, fmt.Errorf("insert kb_metadata %s: %w", k, err)
		}
	}

	prodStmt, err := tx.Prepare(`
		INSERT INTO kb_products (
			id, category, name, target_segment, onboarding_status,
			zero_balance, balance_metric, min_balance_inr, max_rate_pct,
			has_lounge, has_cashback, locker_discount_pct, has_rm,
			summary_text, raw_json
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare kb_products insert: %w", err)
	}
	defer prodStmt.Close()

	ftsStmt, err := tx.Prepare(`
		INSERT INTO kb_search_fts (
			id, category, name, target_segment, summary_text, benefits_text, eligibility_text, faqs_text
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare kb_search_fts insert: %w", err)
	}
	defer ftsStmt.Close()

	insertGroup := func(category string, items []json.RawMessage) (int, error) {
		for _, itemRaw := range items {
			rec, fts, err := extractKBProductRecord(category, itemRaw)
			if err != nil {
				return 0, err
			}
			if _, err := prodStmt.Exec(
				rec.ID, rec.Category, rec.Name, rec.TargetSegment, rec.OnboardingStatus,
				rec.ZeroBalance, rec.BalanceMetric, rec.MinBalanceINR, rec.MaxRatePct,
				rec.HasLounge, rec.HasCashback, rec.LockerDiscountPct, rec.HasRM,
				rec.SummaryText, rec.RawJSON,
			); err != nil {
				return 0, fmt.Errorf("insert kb_product %s: %w", rec.ID, err)
			}
			if _, err := ftsStmt.Exec(
				rec.ID, rec.Category, rec.Name, rec.TargetSegment,
				rec.SummaryText, fts.Benefits, fts.Eligibility, fts.FAQs,
			); err != nil {
				return 0, fmt.Errorf("insert kb_search_fts %s: %w", rec.ID, err)
			}
			stats.FTSIndexed++
		}
		return len(items), nil
	}

	if stats.SavingsAccounts, err = insertGroup("savings_account", catalog.SavingsAccounts); err != nil {
		return stats, err
	}
	if stats.CurrentAccounts, err = insertGroup("current_account", curContainer.Products); err != nil {
		return stats, err
	}
	if stats.TermDeposits, err = insertGroup("term_deposit", tdContainer.Products); err != nil {
		return stats, err
	}

	flagStmt, err := tx.Prepare(`INSERT INTO kb_data_quality_flags (id, severity, status, product_id, issue, resolution_applied) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return stats, fmt.Errorf("prepare kb_data_quality_flags insert: %w", err)
	}
	defer flagStmt.Close()

	for _, f := range catalog.DataQualityFlags {
		var prodID any
		if f.ProductID != nil {
			prodID = *f.ProductID
		}
		if _, err := flagStmt.Exec(f.ID, f.Severity, f.Status, prodID, f.Issue, f.ResolutionApplied); err != nil {
			return stats, fmt.Errorf("insert flag %s: %w", f.ID, err)
		}
		stats.DataQualityFlags++
	}

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("commit kb seed tx: %w", err)
	}
	return stats, nil
}

type kbExtractedRow struct {
	ID                string
	Category          string
	Name              string
	TargetSegment     string
	OnboardingStatus  string
	ZeroBalance       int
	BalanceMetric     string
	MinBalanceINR     any
	MaxRatePct        any
	HasLounge         int
	HasCashback       int
	LockerDiscountPct any
	HasRM             int
	SummaryText       string
	RawJSON           string
}

type kbFTSText struct {
	Benefits    string
	Eligibility string
	FAQs        string
}

func extractKBProductRecord(defaultCategory string, raw json.RawMessage) (kbExtractedRow, kbFTSText, error) {
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return kbExtractedRow{}, kbFTSText{}, fmt.Errorf("unmarshal kb product: %w", err)
	}

	cat := stringVal(m["category"])
	if cat == "" {
		cat = defaultCategory
	}
	status := stringVal(m["onboarding_status"])
	if status == "" {
		status = "active"
	}

	row := kbExtractedRow{
		ID:               stringVal(m["id"]),
		Category:         cat,
		Name:             stringVal(m["name"]),
		TargetSegment:    stringVal(m["target_segment"]),
		OnboardingStatus: status,
		RawJSON:          string(raw),
	}

	if br, ok := m["balance_requirement"].(map[string]any); ok {
		if boolVal(br["zero_balance_eligible"]) {
			row.ZeroBalance = 1
		}
		row.BalanceMetric = stringVal(br["metric"])
		if amt, ok := firstInt(br["amount_inr"], br["urban_branch_inr"], br["core_branch_inr"]); ok {
			row.MinBalanceINR = amt
		}
	} else if minDep, ok := firstInt(m["min_deposit_amount"]); ok {
		row.MinBalanceINR = minDep
		if minDep == 0 {
			row.ZeroBalance = 1
		}
	}

	if intr, ok := m["interest"].(map[string]any); ok {
		if r, ok := floatVal(intr["max_rate_pct_pa"]); ok {
			row.MaxRatePct = r
		}
	} else if r, ok := firstFloat(m["interest_rate_senior_max_pct_pa"], m["interest_rate_general_max_pct_pa"]); ok {
		row.MaxRatePct = r
	}

	if la, ok := m["lounge_access"].(map[string]any); ok && boolVal(la["available"]) {
		row.HasLounge = 1
	}
	if cb, ok := m["cashback"].(map[string]any); ok && boolVal(cb["available"]) {
		row.HasCashback = 1
	}
	if lb, ok := m["locker_benefit"].(map[string]any); ok {
		if disc, ok := firstInt(lb["discount_pct"]); ok {
			row.LockerDiscountPct = disc
		}
	}
	if boolVal(m["relationship_manager"]) {
		row.HasRM = 1
	}

	row.SummaryText = buildKBSummaryText(m)

	fts := kbFTSText{
		Benefits:    joinTextParts(m["key_benefits"], m["additional_benefits"], m["key_features"], m["debit_card"], m["lounge_access"], m["locker_benefit"], m["cashback"], m["notable_conditions"]),
		Eligibility: joinTextParts(m["eligibility"], m["documents_required"], m["ideal_customer_profile"], m["best_suited_for"], m["exclusions"], m["status_note"]),
		FAQs:        joinTextParts(m["faqs"]),
	}
	return row, fts, nil
}

func buildKBSummaryText(m map[string]any) string {
	for _, key := range []string{"key_benefit_summary", "overview", "best_suited_for", "status_note"} {
		if s := stringVal(m[key]); s != "" {
			return s
		}
	}
	if br, ok := m["balance_requirement"].(map[string]any); ok {
		if s := stringVal(br["notes"]); s != "" {
			return s
		}
	}
	if arr, ok := m["key_benefits"].([]any); ok && len(arr) > 0 {
		if s := stringVal(arr[0]); s != "" {
			return s
		}
	}
	return ""
}

func joinTextParts(values ...any) string {
	var parts []string
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if s := strings.TrimSpace(x); s != "" {
				parts = append(parts, s)
			}
		case int:
			parts = append(parts, fmt.Sprintf("%d", x))
		case int64:
			parts = append(parts, fmt.Sprintf("%d", x))
		case float64:
			parts = append(parts, fmt.Sprintf("%.0f", x))
		case []string:
			for _, item := range x {
				walk(item)
			}
		case []map[string]string:
			for _, m := range x {
				for _, val := range m {
					walk(val)
				}
			}
		case []any:
			for _, item := range x {
				walk(item)
			}
		case map[string]any:
			for _, val := range x {
				walk(val)
			}
		}
	}
	for _, v := range values {
		walk(v)
	}
	return strings.Join(parts, " | ")
}

func stringVal(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func boolVal(v any) bool {
	b, _ := v.(bool)
	return b
}

func floatVal(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

func firstFloat(vals ...any) (float64, bool) {
	for _, v := range vals {
		if f, ok := v.(float64); ok {
			return f, true
		}
	}
	return 0, false
}

func firstInt(vals ...any) (int64, bool) {
	for _, v := range vals {
		if f, ok := v.(float64); ok {
			return int64(f), true
		}
	}
	return 0, false
}
