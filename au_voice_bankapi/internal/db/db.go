package db

import (
	"database/sql"
	"fmt"
	"os"

	_ "modernc.org/sqlite"
)

// Connect opens the local SQLite database configured via SQLITE_PATH (default: bank.db).
func Connect() (*sql.DB, error) {
	dbPath := os.Getenv("SQLITE_PATH")
	if dbPath == "" {
		dbPath = "bank.db"
	}
	return ConnectPath(dbPath)
}

// ConnectPath opens a local SQLite database at dbPath with WAL and foreign keys enabled.
func ConnectPath(dbPath string) (*sql.DB, error) {
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open local sqlite: %w", err)
	}

	pragmas := `
		PRAGMA journal_mode = WAL;
		PRAGMA synchronous = NORMAL;
		PRAGMA foreign_keys = ON;
		PRAGMA temp_store = MEMORY;
		PRAGMA busy_timeout = 5000;
	`
	if _, err := conn.Exec(pragmas); err != nil {
		conn.Close()
		return nil, fmt.Errorf("configure sqlite pragmas: %w", err)
	}

	return conn, nil
}

// ConnectRates opens the read-only Rates-at-a-Glance SQLite database (RATES_SQLITE_PATH, rate_at_glance.db, or data/rate_at_glance.db).
func ConnectRates() (*sql.DB, error) {
	if dbPath := os.Getenv("RATES_SQLITE_PATH"); dbPath != "" {
		return ConnectRatesPath(dbPath)
	}
	for _, candidate := range []string{"rate_at_glance.db", "data/rate_at_glance.db"} {
		if _, err := os.Stat(candidate); err == nil {
			return ConnectRatesPath(candidate)
		}
	}
	return nil, fmt.Errorf("rates database not found (tried rate_at_glance.db and data/rate_at_glance.db)")
}

// ConnectRatesPath opens an existing read-only rates SQLite database at dbPath.
func ConnectRatesPath(dbPath string) (*sql.DB, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, fmt.Errorf("stat rates sqlite %s: %w", dbPath, err)
	}
	conn, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open rates sqlite: %w", err)
	}
	pragmas := `
		PRAGMA query_only = ON;
		PRAGMA temp_store = MEMORY;
		PRAGMA busy_timeout = 5000;
	`
	if _, err := conn.Exec(pragmas); err != nil {
		conn.Close()
		return nil, fmt.Errorf("configure rates sqlite pragmas: %w", err)
	}
	return conn, nil
}

// InitSchema creates the normalized relational tables and voice-agent indexes if they do not exist.
func InitSchema(conn *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS customers (
		cif_id TEXT PRIMARY KEY,
		customer_name TEXT NOT NULL,
		mobile_no TEXT NOT NULL UNIQUE,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now'))
	);

	CREATE TABLE IF NOT EXISTS account_debit_card_map (
		account_type TEXT PRIMARY KEY,
		debit_card_name TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS savings_accounts (
		account_number TEXT PRIMARY KEY,
		cif_id TEXT NOT NULL,
		account_type TEXT NOT NULL,
		balance REAL NOT NULL DEFAULT 0,
		is_primary INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (cif_id) REFERENCES customers(cif_id),
		FOREIGN KEY (account_type) REFERENCES account_debit_card_map(account_type)
	);

	CREATE TABLE IF NOT EXISTS fixed_deposits (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		cif_id TEXT NOT NULL,
		fd_balance REAL NOT NULL,
		fd_interest_rate REAL NOT NULL,
		fd_maturity_date TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (cif_id) REFERENCES customers(cif_id)
	);

	CREATE TABLE IF NOT EXISTS loans (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		cif_id TEXT NOT NULL,
		loan_balance REAL NOT NULL,
		emi_amount REAL NOT NULL,
		emis_paid INTEGER NOT NULL DEFAULT 0,
		emis_left INTEGER NOT NULL DEFAULT 0,
		emi_due_date TEXT NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (cif_id) REFERENCES customers(cif_id)
	);

	CREATE TABLE IF NOT EXISTS debit_cards (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		cif_id TEXT NOT NULL,
		account_number TEXT,
		card_last4 TEXT NOT NULL,
		card_type TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'ACTIVE',
		ecom_enabled INTEGER NOT NULL DEFAULT 0,
		pos_enabled INTEGER NOT NULL DEFAULT 0,
		atm_enabled INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (cif_id) REFERENCES customers(cif_id),
		FOREIGN KEY (account_number) REFERENCES savings_accounts(account_number),
		UNIQUE (cif_id, card_last4)
	);

	CREATE TABLE IF NOT EXISTS credit_cards (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		cif_id TEXT NOT NULL,
		card_last4 TEXT NOT NULL,
		card_type TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'ACTIVE',
		cc_outstanding REAL NOT NULL DEFAULT 0,
		cc_limit REAL NOT NULL DEFAULT 0,
		cc_due_date TEXT NOT NULL DEFAULT '',
		cc_bill_date TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		updated_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (cif_id) REFERENCES customers(cif_id),
		UNIQUE (cif_id, card_last4)
	);

	CREATE TABLE IF NOT EXISTS transactions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		account_number TEXT NOT NULL,
		cif_id TEXT NOT NULL,
		txn_date TEXT NOT NULL,
		txn_description TEXT NOT NULL,
		txn_type TEXT NOT NULL,
		amount REAL NOT NULL,
		created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%SZ', 'now')),
		FOREIGN KEY (account_number) REFERENCES savings_accounts(account_number),
		FOREIGN KEY (cif_id) REFERENCES customers(cif_id)
	);

	CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		cif_id TEXT DEFAULT '',
		intent TEXT NOT NULL,
		confirmed INTEGER DEFAULT 0,
		system_call TEXT NOT NULL,
		outcome TEXT NOT NULL,
		error_msg TEXT DEFAULT '',
		escalated INTEGER DEFAULT 0
	);

	CREATE INDEX IF NOT EXISTS idx_savings_cif_covering
		ON savings_accounts(cif_id, account_number, account_type, balance, is_primary);

	CREATE INDEX IF NOT EXISTS idx_fd_cif ON fixed_deposits(cif_id);
	CREATE INDEX IF NOT EXISTS idx_fd_maturity ON fixed_deposits(fd_maturity_date);

	CREATE INDEX IF NOT EXISTS idx_loans_cif ON loans(cif_id);
	CREATE INDEX IF NOT EXISTS idx_loans_due_date ON loans(emi_due_date);

	CREATE INDEX IF NOT EXISTS idx_debit_cards_cif ON debit_cards(cif_id);
	CREATE INDEX IF NOT EXISTS idx_debit_cards_last4 ON debit_cards(card_last4);

	CREATE INDEX IF NOT EXISTS idx_credit_cards_cif ON credit_cards(cif_id);
	CREATE INDEX IF NOT EXISTS idx_credit_cards_last4 ON credit_cards(card_last4);

	CREATE INDEX IF NOT EXISTS idx_txn_acct_date
		ON transactions(account_number, txn_date DESC, id DESC);

	CREATE INDEX IF NOT EXISTS idx_txn_cif_date
		ON transactions(cif_id, txn_date DESC, id DESC);

	CREATE INDEX IF NOT EXISTS idx_audit_cif
		ON audit_logs(cif_id, id DESC);

	CREATE VIEW IF NOT EXISTS customer_master_view AS
	WITH numbered_accounts AS (
		SELECT
			cif_id,
			account_number,
			account_type,
			balance,
			ROW_NUMBER() OVER (
				PARTITION BY cif_id
				ORDER BY is_primary DESC, account_number ASC
			) AS slot
		FROM savings_accounts
	),
	pivoted_accounts AS (
		SELECT
			cif_id,
			MAX(CASE WHEN slot = 1 THEN account_number END) AS savings_acct_1,
			MAX(CASE WHEN slot = 1 THEN account_type END)   AS savings_acct_1_type,
			MAX(CASE WHEN slot = 1 THEN balance END)        AS balance_1,
			MAX(CASE WHEN slot = 2 THEN account_number END) AS savings_acct_2,
			MAX(CASE WHEN slot = 2 THEN account_type END)   AS savings_acct_2_type,
			MAX(CASE WHEN slot = 2 THEN balance END)        AS balance_2,
			MAX(CASE WHEN slot = 3 THEN account_number END) AS savings_acct_3,
			MAX(CASE WHEN slot = 3 THEN account_type END)   AS savings_acct_3_type,
			MAX(CASE WHEN slot = 3 THEN balance END)        AS balance_3
		FROM numbered_accounts
		GROUP BY cif_id
	)
	SELECT
		c.customer_name                            AS "Customer Name",
		c.mobile_no                                AS "Mobile No",
		c.cif_id                                   AS "CIF ID",
		pa.savings_acct_1                          AS "Savings Acct 1",
		pa.savings_acct_1_type                     AS "Savings Acct 1 Type",
		pa.balance_1                               AS "Balance 1",
		pa.savings_acct_2                          AS "Savings Acct 2",
		pa.savings_acct_2_type                     AS "Savings Acct 2 Type",
		pa.balance_2                               AS "Balance 2",
		pa.savings_acct_3                          AS "Savings Acct 3",
		pa.savings_acct_3_type                     AS "Savings Acct 3 Type",
		pa.balance_3                               AS "Balance 3",
		fd.fd_balance                              AS "FD Balance",
		CASE WHEN fd.fd_interest_rate IS NOT NULL THEN printf('%.2f%%', fd.fd_interest_rate) END AS "FD Interest Rate",
		fd.fd_maturity_date                        AS "FD Maturity Date",
		l.loan_balance                             AS "Loan Balance",
		l.emi_amount                               AS "EMI Amount",
		l.emis_paid                                AS "EMIs Paid",
		l.emis_left                                AS "EMIs Left",
		l.emi_due_date                             AS "Emi Due Date",
		dc.card_last4                              AS "Debit Card Last4",
		CASE dc.ecom_enabled WHEN 1 THEN 'Enabled' WHEN 0 THEN 'Disabled' END AS "ECOM",
		CASE dc.pos_enabled  WHEN 1 THEN 'Enabled' WHEN 0 THEN 'Disabled' END AS "POS",
		CASE dc.atm_enabled  WHEN 1 THEN 'Enabled' WHEN 0 THEN 'Disabled' END AS "ATM",
		cc.card_last4                              AS "Credit Card Last4",
		cc.card_type                               AS "Credit Card Type",
		cc.cc_outstanding                          AS "CC Outstanding",
		cc.cc_limit                                AS "CC Limit",
		cc.cc_due_date                             AS "CC Due Date",
		cc.cc_bill_date                            AS "CC Bill Date"
	FROM customers c
	LEFT JOIN pivoted_accounts pa ON pa.cif_id = c.cif_id
	LEFT JOIN fixed_deposits fd   ON fd.cif_id = c.cif_id
	LEFT JOIN loans l             ON l.cif_id = c.cif_id
	LEFT JOIN debit_cards dc      ON dc.cif_id = c.cif_id
	LEFT JOIN credit_cards cc     ON cc.cif_id = c.cif_id
	ORDER BY c.cif_id ASC;
	`

	_, err := conn.Exec(schema)
	return err
}
