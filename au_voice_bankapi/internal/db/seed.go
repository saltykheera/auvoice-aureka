package db

import (
	"database/sql"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SeedStats reports how many normalized rows were loaded from CSVs.
type SeedStats struct {
	CardMappings    int
	Customers       int
	SavingsAccounts int
	FixedDeposits   int
	Loans           int
	DebitCards      int
	CreditCards     int
	Transactions    int
}

// SeedFromCSVDir reads accdebitmap.csv, customerData.csv, and transactions.csv without modifying them,
// normalizes dates/numbers/enums, and populates the SQLite database inside a single transaction.
func SeedFromCSVDir(conn *sql.DB, dataDir string, reset bool) (SeedStats, error) {
	var stats SeedStats

	if !reset {
		var count int
		if err := conn.QueryRow("SELECT COUNT(*) FROM customers").Scan(&count); err != nil {
			return stats, fmt.Errorf("check existing customers: %w", err)
		}
		if count > 0 {
			return stats, nil
		}
	}

	cardMapRows, err := readCSVRows(filepath.Join(dataDir, "accdebitmap.csv"))
	if err != nil {
		return stats, err
	}
	custRows, err := readCSVRows(filepath.Join(dataDir, "customerData.csv"))
	if err != nil {
		return stats, err
	}
	txnRows, err := readCSVRows(filepath.Join(dataDir, "transactions.csv"))
	if err != nil {
		return stats, err
	}

	tx, err := conn.Begin()
	if err != nil {
		return stats, fmt.Errorf("begin seed tx: %w", err)
	}
	defer tx.Rollback()

	if reset {
		if err := clearAllTables(tx); err != nil {
			return stats, err
		}
	}

	cardTypeByAcctType, err := insertCardMappings(tx, cardMapRows, &stats)
	if err != nil {
		return stats, err
	}

	cifByAccount, err := insertCustomersAndProducts(tx, custRows, cardTypeByAcctType, &stats)
	if err != nil {
		return stats, err
	}

	if err := insertTransactions(tx, txnRows, cifByAccount, &stats); err != nil {
		return stats, err
	}

	if err := tx.Commit(); err != nil {
		return stats, fmt.Errorf("commit seed tx: %w", err)
	}

	return stats, nil
}

func clearAllTables(tx *sql.Tx) error {
	tables := []string{
		"audit_logs",
		"transactions",
		"credit_cards",
		"debit_cards",
		"loans",
		"fixed_deposits",
		"savings_accounts",
		"account_debit_card_map",
		"customers",
	}
	for _, tbl := range tables {
		if _, err := tx.Exec("DELETE FROM " + tbl); err != nil {
			return fmt.Errorf("clear %s: %w", tbl, err)
		}
	}
	return nil
}

func insertCardMappings(tx *sql.Tx, rows []map[string]string, stats *SeedStats) (map[string]string, error) {
	stmt, err := tx.Prepare(`INSERT INTO account_debit_card_map (account_type, debit_card_name) VALUES (?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare account_debit_card_map insert: %w", err)
	}
	defer stmt.Close()

	mapping := make(map[string]string, len(rows))
	for _, r := range rows {
		acctType := strings.TrimSpace(r["Account Type"])
		cardName := strings.TrimSpace(r["Debit Card"])
		if acctType == "" {
			continue
		}
		if _, err := stmt.Exec(acctType, cardName); err != nil {
			return nil, fmt.Errorf("insert card mapping %q: %w", acctType, err)
		}
		mapping[acctType] = cardName
		stats.CardMappings++
	}
	return mapping, nil
}

func insertCustomersAndProducts(
	tx *sql.Tx,
	rows []map[string]string,
	cardTypeByAcctType map[string]string,
	stats *SeedStats,
) (map[string]string, error) {
	custStmt, err := tx.Prepare(`INSERT INTO customers (cif_id, customer_name, mobile_no) VALUES (?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare customers insert: %w", err)
	}
	defer custStmt.Close()

	acctStmt, err := tx.Prepare(`INSERT INTO savings_accounts (account_number, cif_id, account_type, balance, is_primary) VALUES (?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare savings_accounts insert: %w", err)
	}
	defer acctStmt.Close()

	fdStmt, err := tx.Prepare(`INSERT INTO fixed_deposits (cif_id, fd_balance, fd_interest_rate, fd_maturity_date) VALUES (?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare fixed_deposits insert: %w", err)
	}
	defer fdStmt.Close()

	loanStmt, err := tx.Prepare(`INSERT INTO loans (cif_id, loan_balance, emi_amount, emis_paid, emis_left, emi_due_date) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare loans insert: %w", err)
	}
	defer loanStmt.Close()

	dcStmt, err := tx.Prepare(`INSERT INTO debit_cards (cif_id, account_number, card_last4, card_type, status, ecom_enabled, pos_enabled, atm_enabled) VALUES (?, ?, ?, ?, 'ACTIVE', ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare debit_cards insert: %w", err)
	}
	defer dcStmt.Close()

	ccStmt, err := tx.Prepare(`INSERT INTO credit_cards (cif_id, card_last4, card_type, status, cc_outstanding, cc_limit, cc_due_date, cc_bill_date) VALUES (?, ?, ?, 'ACTIVE', ?, ?, ?, ?)`)
	if err != nil {
		return nil, fmt.Errorf("prepare credit_cards insert: %w", err)
	}
	defer ccStmt.Close()

	cifByAccount := make(map[string]string)

	for _, r := range rows {
		cifID := strings.TrimSpace(r["CIF ID"])
		name := strings.TrimSpace(r["Customer Name"])
		mobile := strings.TrimSpace(r["Mobile No"])

		if _, err := custStmt.Exec(cifID, name, mobile); err != nil {
			return nil, fmt.Errorf("insert customer %s: %w", cifID, err)
		}
		stats.Customers++

		var primaryAcct, primaryAcctType string
		for slot := 1; slot <= 3; slot++ {
			acctNum := strings.TrimSpace(r[fmt.Sprintf("Savings Acct %d", slot)])
			acctType := strings.TrimSpace(r[fmt.Sprintf("Savings Acct %d Type", slot)])
			balStr := strings.TrimSpace(r[fmt.Sprintf("Balance %d", slot)])
			if acctNum == "" {
				continue
			}
			bal, err := parseFloat(balStr)
			if err != nil {
				return nil, fmt.Errorf("customer %s balance %d: %w", cifID, slot, err)
			}
			isPrimary := 0
			if slot == 1 {
				isPrimary = 1
				primaryAcct = acctNum
				primaryAcctType = acctType
			}
			if _, err := acctStmt.Exec(acctNum, cifID, acctType, bal, isPrimary); err != nil {
				return nil, fmt.Errorf("insert savings account %s: %w", acctNum, err)
			}
			cifByAccount[acctNum] = cifID
			stats.SavingsAccounts++
		}

		if fdBalStr := strings.TrimSpace(r["FD Balance"]); fdBalStr != "" {
			fdBal, err := parseFloat(fdBalStr)
			if err != nil {
				return nil, fmt.Errorf("customer %s FD balance: %w", cifID, err)
			}
			fdRate, err := parsePercent(r["FD Interest Rate"])
			if err != nil {
				return nil, fmt.Errorf("customer %s FD rate: %w", cifID, err)
			}
			fdMat, err := parseISODate(r["FD Maturity Date"])
			if err != nil {
				return nil, fmt.Errorf("customer %s FD maturity: %w", cifID, err)
			}
			if _, err := fdStmt.Exec(cifID, fdBal, fdRate, fdMat); err != nil {
				return nil, fmt.Errorf("insert FD for %s: %w", cifID, err)
			}
			stats.FixedDeposits++
		}

		if loanBalStr := strings.TrimSpace(r["Loan Balance"]); loanBalStr != "" {
			loanBal, err := parseFloat(loanBalStr)
			if err != nil {
				return nil, fmt.Errorf("customer %s loan balance: %w", cifID, err)
			}
			emiAmt, err := parseFloat(r["EMI Amount"])
			if err != nil {
				return nil, fmt.Errorf("customer %s EMI amount: %w", cifID, err)
			}
			emisPaid, err := strconv.Atoi(strings.TrimSpace(r["EMIs Paid"]))
			if err != nil {
				return nil, fmt.Errorf("customer %s EMIs paid: %w", cifID, err)
			}
			emisLeft, err := strconv.Atoi(strings.TrimSpace(r["EMIs Left"]))
			if err != nil {
				return nil, fmt.Errorf("customer %s EMIs left: %w", cifID, err)
			}
			emiDue, err := parseISODate(r["Emi Due Date"])
			if err != nil {
				return nil, fmt.Errorf("customer %s EMI due date: %w", cifID, err)
			}
			if _, err := loanStmt.Exec(cifID, loanBal, emiAmt, emisPaid, emisLeft, emiDue); err != nil {
				return nil, fmt.Errorf("insert loan for %s: %w", cifID, err)
			}
			stats.Loans++
		}

		if dcLast4 := strings.TrimSpace(r["Debit Card Last4"]); dcLast4 != "" {
			dcType := cardTypeByAcctType[primaryAcctType]
			var acctArg any
			if primaryAcct != "" {
				acctArg = primaryAcct
			}
			ecom := parseEnabled(r["ECOM"])
			pos := parseEnabled(r["POS"])
			atm := parseEnabled(r["ATM"])
			if _, err := dcStmt.Exec(cifID, acctArg, dcLast4, dcType, ecom, pos, atm); err != nil {
				return nil, fmt.Errorf("insert debit card for %s: %w", cifID, err)
			}
			stats.DebitCards++
		}

		if ccLast4 := strings.TrimSpace(r["Credit Card Last4"]); ccLast4 != "" {
			ccType := strings.TrimSpace(r["Credit Card Type"])
			ccOut, err := parseFloat(r["CC Outstanding"])
			if err != nil {
				return nil, fmt.Errorf("customer %s CC outstanding: %w", cifID, err)
			}
			ccLimit, err := parseFloat(r["CC Limit"])
			if err != nil {
				return nil, fmt.Errorf("customer %s CC limit: %w", cifID, err)
			}
			ccDue, err := parseISODate(r["CC Due Date"])
			if err != nil {
				return nil, fmt.Errorf("customer %s CC due date: %w", cifID, err)
			}
			ccBill, err := parseISODate(r["CC Bill Date"])
			if err != nil {
				return nil, fmt.Errorf("customer %s CC bill date: %w", cifID, err)
			}
			if _, err := ccStmt.Exec(cifID, ccLast4, ccType, ccOut, ccLimit, ccDue, ccBill); err != nil {
				return nil, fmt.Errorf("insert credit card for %s: %w", cifID, err)
			}
			stats.CreditCards++
		}
	}

	return cifByAccount, nil
}

func insertTransactions(
	tx *sql.Tx,
	rows []map[string]string,
	cifByAccount map[string]string,
	stats *SeedStats,
) error {
	stmt, err := tx.Prepare(`INSERT INTO transactions (account_number, cif_id, txn_date, txn_description, txn_type, amount) VALUES (?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return fmt.Errorf("prepare transactions insert: %w", err)
	}
	defer stmt.Close()

	for i, r := range rows {
		acctNum := strings.TrimSpace(r["Account No"])
		cifID, ok := cifByAccount[acctNum]
		if !ok {
			return fmt.Errorf("transaction row %d references unknown account %q", i+2, acctNum)
		}
		txnDate, err := parseISODate(r["Txn Date"])
		if err != nil {
			return fmt.Errorf("transaction row %d date: %w", i+2, err)
		}
		desc := strings.TrimSpace(r["Txn Description"])
		txnType := strings.ToUpper(strings.TrimSpace(r["Txn Type"]))
		amount, err := parseFloat(r["Amount"])
		if err != nil {
			return fmt.Errorf("transaction row %d amount: %w", i+2, err)
		}

		if _, err := stmt.Exec(acctNum, cifID, txnDate, desc, txnType, amount); err != nil {
			return fmt.Errorf("insert transaction row %d: %w", i+2, err)
		}
		stats.Transactions++
	}
	return nil
}

func readCSVRows(path string) ([]map[string]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read csv %s: %w", path, err)
	}
	if len(records) < 2 {
		return nil, nil
	}

	headers := records[0]
	rows := make([]map[string]string, 0, len(records)-1)
	for _, rec := range records[1:] {
		row := make(map[string]string, len(headers))
		for i, h := range headers {
			if i < len(rec) {
				row[strings.TrimSpace(h)] = rec[i]
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

func parseISODate(raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "", nil
	}
	layouts := []string{
		"02-Jan-2006",
		"2006-01-02 15:04:05",
		"2006-01-02 3:04:05",
		"2006-01-02",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, val); err == nil {
			return t.Format("2006-01-02"), nil
		}
	}
	return "", fmt.Errorf("unrecognized date format %q", raw)
}

func parseFloat(raw string) (float64, error) {
	return strconv.ParseFloat(strings.TrimSpace(raw), 64)
}

func parsePercent(raw string) (float64, error) {
	cleaned := strings.TrimSuffix(strings.TrimSpace(raw), "%")
	return strconv.ParseFloat(strings.TrimSpace(cleaned), 64)
}

func parseEnabled(raw string) int {
	if strings.EqualFold(strings.TrimSpace(raw), "Enabled") {
		return 1
	}
	return 0
}
