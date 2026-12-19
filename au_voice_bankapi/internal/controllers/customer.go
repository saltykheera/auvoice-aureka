package controllers

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"bank-backend/internal/models"
)

type CustomerController struct {
	db *sql.DB
}

func NewCustomerController(db *sql.DB) *CustomerController {
	return &CustomerController{db: db}
}

// LoadCustomerContext fetches the full normalized customer bundle in minimal indexed queries.
func LoadCustomerContext(ctx context.Context, conn *sql.DB, cifID string) (*models.CustomerContext, error) {
	var out models.CustomerContext
	err := conn.QueryRowContext(ctx,
		`SELECT cif_id, customer_name, mobile_no FROM customers WHERE cif_id = ?`, cifID,
	).Scan(&out.CIFID, &out.CustomerName, &out.MobileNo)
	if err != nil {
		return nil, err
	}

	savings, err := fetchSavingsAccounts(ctx, conn, cifID, true)
	if err != nil {
		return nil, err
	}
	fds, err := fetchFixedDeposits(ctx, conn, cifID)
	if err != nil {
		return nil, err
	}
	loans, err := fetchLoans(ctx, conn, cifID)
	if err != nil {
		return nil, err
	}
	debitCards, err := fetchDebitCards(ctx, conn, cifID)
	if err != nil {
		return nil, err
	}
	creditCards, err := fetchCreditCards(ctx, conn, cifID)
	if err != nil {
		return nil, err
	}

	out.SavingsAccounts = savings
	out.FixedDeposits = fds
	out.Loans = loans
	out.DebitCards = debitCards
	out.CreditCards = creditCards
	return &out, nil
}

func (c *CustomerController) Context(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	bundle, err := LoadCustomerContext(r.Context(), c.db, cifID)
	if errors.Is(err, sql.ErrNoRows) {
		models.WriteJSON(w, http.StatusNotFound, models.APIResponse{Success: false, Error: "customer not found"})
		return
	}
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: bundle})
}

func (c *CustomerController) Accounts(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	accounts, err := fetchSavingsAccounts(r.Context(), c.db, cifID, false)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: accounts})
}

func (c *CustomerController) FixedDeposits(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	fds, err := fetchFixedDeposits(r.Context(), c.db, cifID)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: fds})
}

func (c *CustomerController) Loans(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	loans, err := fetchLoans(r.Context(), c.db, cifID)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: loans})
}

func (c *CustomerController) Cards(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	dcs, err := fetchDebitCards(r.Context(), c.db, cifID)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	ccs, err := fetchCreditCards(r.Context(), c.db, cifID)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]any{
			"debit_cards":  dcs,
			"credit_cards": ccs,
		},
	})
}

func (c *CustomerController) Transactions(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	limit := parseLimitParam(r, 5, 50)
	txnType, ok := parseTxnTypeFilter(r)
	if !ok {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "type must be CREDIT or DEBIT"})
		return
	}

	txns, err := queryTransactions(r.Context(), c.db, "cif_id = ?", []any{cifID}, txnType, limit)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: txns})
}

func (c *CustomerController) AccountTransactions(w http.ResponseWriter, r *http.Request) {
	cifID := r.PathValue("cif_id")
	accountRef := strings.TrimSpace(r.PathValue("account_ref"))
	limit := parseLimitParam(r, 5, 50)
	txnType, ok := parseTxnTypeFilter(r)
	if !ok {
		models.WriteJSON(w, http.StatusBadRequest, models.APIResponse{Success: false, Error: "type must be CREDIT or DEBIT"})
		return
	}

	acctNum, status, errMsg := resolveCustomerAccount(r.Context(), c.db, cifID, accountRef)
	if errMsg != "" {
		models.WriteJSON(w, status, models.APIResponse{Success: false, Error: errMsg})
		return
	}

	txns, err := queryTransactions(r.Context(), c.db, "account_number = ?", []any{acctNum}, txnType, limit)
	if err != nil {
		models.WriteJSON(w, http.StatusInternalServerError, models.APIResponse{Success: false, Error: err.Error()})
		return
	}
	models.WriteJSON(w, http.StatusOK, models.APIResponse{Success: true, Data: txns})
}

func fetchSavingsAccounts(ctx context.Context, conn *sql.DB, cifID string, includeRecentTxns bool) ([]models.SavingsAccount, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT sa.account_number, sa.account_type, sa.balance, sa.is_primary, COALESCE(m.debit_card_name, '')
		FROM savings_accounts sa
		LEFT JOIN account_debit_card_map m ON m.account_type = sa.account_type
		WHERE sa.cif_id = ?
		ORDER BY sa.is_primary DESC, sa.account_number ASC`, cifID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := make([]models.SavingsAccount, 0)
	acctNumbers := make([]string, 0)
	for rows.Next() {
		var acctNum string
		var isPrimary int
		var acc models.SavingsAccount
		if err := rows.Scan(&acctNum, &acc.AccountType, &acc.Balance, &isPrimary, &acc.LinkedDebitCard); err != nil {
			return nil, err
		}
		acc.MaskedAccountNumber = models.MaskAccount(acctNum)
		acc.Last4 = models.Last4(acctNum)
		acc.IsPrimary = isPrimary == 1
		accounts = append(accounts, acc)
		acctNumbers = append(acctNumbers, acctNum)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if !includeRecentTxns || len(accounts) == 0 {
		return accounts, nil
	}

	txnsByAcct, err := fetchRecentTxnsPerAccount(ctx, conn, cifID, 5)
	if err != nil {
		return nil, err
	}
	for i, acctNum := range acctNumbers {
		if list, ok := txnsByAcct[acctNum]; ok {
			accounts[i].RecentTransactions = list
		} else {
			accounts[i].RecentTransactions = []models.Transaction{}
		}
	}
	return accounts, nil
}

func fetchRecentTxnsPerAccount(ctx context.Context, conn *sql.DB, cifID string, perAccountLimit int) (map[string][]models.Transaction, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT id, account_number, txn_date, txn_description, txn_type, amount
		FROM (
			SELECT id, account_number, txn_date, txn_description, txn_type, amount,
			       ROW_NUMBER() OVER (PARTITION BY account_number ORDER BY txn_date DESC, id DESC) AS rn
			FROM transactions
			WHERE cif_id = ?
		)
		WHERE rn <= ?
		ORDER BY account_number ASC, txn_date DESC, id DESC`, cifID, perAccountLimit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	grouped := make(map[string][]models.Transaction)
	for rows.Next() {
		var acctNum string
		var t models.Transaction
		if err := rows.Scan(&t.ID, &acctNum, &t.Date, &t.Description, &t.Type, &t.Amount); err != nil {
			return nil, err
		}
		t.MaskedAccountNumber = models.MaskAccount(acctNum)
		t.AccountLast4 = models.Last4(acctNum)
		grouped[acctNum] = append(grouped[acctNum], t)
	}
	return grouped, rows.Err()
}

func fetchFixedDeposits(ctx context.Context, conn *sql.DB, cifID string) ([]models.FixedDeposit, error) {
	rows, err := conn.QueryContext(ctx,
		`SELECT id, fd_balance, fd_interest_rate, fd_maturity_date FROM fixed_deposits WHERE cif_id = ? ORDER BY id ASC`, cifID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	fds := make([]models.FixedDeposit, 0)
	for rows.Next() {
		var fd models.FixedDeposit
		if err := rows.Scan(&fd.ID, &fd.Balance, &fd.InterestRate, &fd.MaturityDate); err != nil {
			return nil, err
		}
		fds = append(fds, fd)
	}
	return fds, rows.Err()
}

func fetchLoans(ctx context.Context, conn *sql.DB, cifID string) ([]models.Loan, error) {
	rows, err := conn.QueryContext(ctx,
		`SELECT id, loan_balance, emi_amount, emis_paid, emis_left, emi_due_date FROM loans WHERE cif_id = ? ORDER BY id ASC`, cifID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	loans := make([]models.Loan, 0)
	for rows.Next() {
		var l models.Loan
		if err := rows.Scan(&l.ID, &l.Balance, &l.EMIAmount, &l.EMIsPaid, &l.EMIsLeft, &l.EMIDueDate); err != nil {
			return nil, err
		}
		loans = append(loans, l)
	}
	return loans, rows.Err()
}

func fetchDebitCards(ctx context.Context, conn *sql.DB, cifID string) ([]models.DebitCard, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT id, card_last4, card_type, COALESCE(account_number, ''), status, ecom_enabled, pos_enabled, atm_enabled
		FROM debit_cards WHERE cif_id = ? ORDER BY id ASC`, cifID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := make([]models.DebitCard, 0)
	for rows.Next() {
		var dc models.DebitCard
		var acctNum string
		var ecom, pos, atm int
		if err := rows.Scan(&dc.ID, &dc.Last4, &dc.CardType, &acctNum, &dc.Status, &ecom, &pos, &atm); err != nil {
			return nil, err
		}
		if acctNum != "" {
			dc.LinkedAccountLast4 = models.Last4(acctNum)
		}
		dc.ECOMEnabled = ecom == 1
		dc.POSEnabled = pos == 1
		dc.ATMEnabled = atm == 1
		cards = append(cards, dc)
	}
	return cards, rows.Err()
}

func fetchCreditCards(ctx context.Context, conn *sql.DB, cifID string) ([]models.CreditCard, error) {
	rows, err := conn.QueryContext(ctx, `
		SELECT id, card_last4, card_type, status, cc_outstanding, cc_limit, cc_due_date, cc_bill_date
		FROM credit_cards WHERE cif_id = ? ORDER BY id ASC`, cifID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	cards := make([]models.CreditCard, 0)
	for rows.Next() {
		var cc models.CreditCard
		if err := rows.Scan(&cc.ID, &cc.Last4, &cc.CardType, &cc.Status, &cc.Outstanding, &cc.Limit, &cc.DueDate, &cc.BillDate); err != nil {
			return nil, err
		}
		cards = append(cards, cc)
	}
	return cards, rows.Err()
}

func queryTransactions(ctx context.Context, conn *sql.DB, filterSQL string, args []any, txnType string, limit int) ([]models.Transaction, error) {
	query := `SELECT id, account_number, txn_date, txn_description, txn_type, amount FROM transactions WHERE ` + filterSQL
	if txnType != "" {
		query += ` AND txn_type = ?`
		args = append(args, txnType)
	}
	query += ` ORDER BY txn_date DESC, id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := conn.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	txns := make([]models.Transaction, 0)
	for rows.Next() {
		var acctNum string
		var t models.Transaction
		if err := rows.Scan(&t.ID, &acctNum, &t.Date, &t.Description, &t.Type, &t.Amount); err != nil {
			return nil, err
		}
		t.MaskedAccountNumber = models.MaskAccount(acctNum)
		t.AccountLast4 = models.Last4(acctNum)
		txns = append(txns, t)
	}
	return txns, rows.Err()
}

func resolveCustomerAccount(ctx context.Context, conn *sql.DB, cifID, accountRef string) (string, int, string) {
	if accountRef == "" {
		return "", http.StatusBadRequest, "account_ref is required"
	}

	rows, err := conn.QueryContext(ctx, `SELECT account_number FROM savings_accounts WHERE cif_id = ?`, cifID)
	if err != nil {
		return "", http.StatusInternalServerError, err.Error()
	}
	defer rows.Close()

	var matches []string
	for rows.Next() {
		var acctNum string
		if err := rows.Scan(&acctNum); err != nil {
			return "", http.StatusInternalServerError, err.Error()
		}
		if acctNum == accountRef || (len(accountRef) == 4 && models.Last4(acctNum) == accountRef) {
			matches = append(matches, acctNum)
		}
	}
	if err := rows.Err(); err != nil {
		return "", http.StatusInternalServerError, err.Error()
	}

	if len(matches) == 0 {
		return "", http.StatusNotFound, "matching savings account not found"
	}
	if len(matches) > 1 {
		return "", http.StatusConflict, "multiple accounts match that suffix; provide full account number"
	}
	return matches[0], http.StatusOK, ""
}

func parseLimitParam(r *http.Request, defaultVal, maxVal int) int {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return defaultVal
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v <= 0 {
		return defaultVal
	}
	if v > maxVal {
		return maxVal
	}
	return v
}

func parseTxnTypeFilter(r *http.Request) (string, bool) {
	raw := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("type")))
	if raw == "" {
		return "", true
	}
	if raw == "CREDIT" || raw == "DEBIT" {
		return raw, true
	}
	return "", false
}
