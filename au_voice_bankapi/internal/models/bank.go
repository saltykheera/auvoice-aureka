package models

import "strings"

// MaskAccount masks all but the last 4 digits of an account number.
func MaskAccount(accountNumber string) string {
	if len(accountNumber) <= 4 {
		return accountNumber
	}
	return strings.Repeat("X", len(accountNumber)-4) + accountNumber[len(accountNumber)-4:]
}

// Last4 returns the trailing 4 characters of an account or card number.
func Last4(value string) string {
	if len(value) <= 4 {
		return value
	}
	return value[len(value)-4:]
}

type AuthVerifyRequest struct {
	CustomerName string `json:"customer_name"`
	MobileNo     string `json:"mobile_no"`
	Name         string `json:"name,omitempty"`          // optional alias
	MobileNumber string `json:"mobile_number,omitempty"` // optional alias
}

// ResolvedName returns the trimmed customer name from either customer_name or name.
func (r AuthVerifyRequest) ResolvedName() string {
	if s := strings.TrimSpace(r.CustomerName); s != "" {
		return s
	}
	return strings.TrimSpace(r.Name)
}

// ResolvedMobile returns the trimmed mobile number from either mobile_no or mobile_number.
func (r AuthVerifyRequest) ResolvedMobile() string {
	if s := strings.TrimSpace(r.MobileNo); s != "" {
		return s
	}
	return strings.TrimSpace(r.MobileNumber)
}

type AuthVerifyResponse struct {
	Verified     bool             `json:"verified"`
	Token        string           `json:"token"`
	CIFID        string           `json:"cif_id"`
	CustomerName string           `json:"customer_name"`
	Context      *CustomerContext `json:"context,omitempty"`
}

type Transaction struct {
	ID                  int64   `json:"id,omitempty"`
	MaskedAccountNumber string  `json:"masked_account_number"`
	AccountLast4        string  `json:"account_last4"`
	Date                string  `json:"txn_date"`
	Description         string  `json:"txn_description"`
	Type                string  `json:"txn_type"`
	Amount              float64 `json:"amount"`
}

type SavingsAccount struct {
	MaskedAccountNumber string        `json:"masked_account_number"`
	Last4               string        `json:"last4"`
	AccountType         string        `json:"account_type"`
	Balance             float64       `json:"balance"`
	IsPrimary           bool          `json:"is_primary"`
	LinkedDebitCard     string        `json:"linked_debit_card"`
	RecentTransactions  []Transaction `json:"recent_transactions,omitempty"`
}

type FixedDeposit struct {
	ID           int64   `json:"id"`
	Balance      float64 `json:"fd_balance"`
	InterestRate float64 `json:"fd_interest_rate"`
	MaturityDate string  `json:"fd_maturity_date"`
}

type Loan struct {
	ID          int64   `json:"id"`
	Balance     float64 `json:"loan_balance"`
	EMIAmount   float64 `json:"emi_amount"`
	EMIsPaid    int     `json:"emis_paid"`
	EMIsLeft    int     `json:"emis_left"`
	EMIDueDate  string  `json:"emi_due_date"`
}

type DebitCard struct {
	ID                  int64  `json:"id"`
	Last4               string `json:"card_last4"`
	CardType            string `json:"card_type"`
	LinkedAccountLast4  string `json:"linked_account_last4,omitempty"`
	Status              string `json:"status"`
	ECOMEnabled         bool   `json:"ecom_enabled"`
	POSEnabled          bool   `json:"pos_enabled"`
	ATMEnabled          bool   `json:"atm_enabled"`
}

type CreditCard struct {
	ID          int64   `json:"id"`
	Last4       string  `json:"card_last4"`
	CardType    string  `json:"card_type"`
	Status      string  `json:"status"`
	Outstanding float64 `json:"cc_outstanding"`
	Limit       float64 `json:"cc_limit"`
	DueDate     string  `json:"cc_due_date"`
	BillDate    string  `json:"cc_bill_date"`
}

type CustomerContext struct {
	CIFID           string           `json:"cif_id"`
	CustomerName    string           `json:"customer_name"`
	MobileNo        string           `json:"mobile_no"`
	SavingsAccounts []SavingsAccount `json:"savings_accounts"`
	FixedDeposits   []FixedDeposit   `json:"fixed_deposits"`
	Loans           []Loan           `json:"loans"`
	DebitCards      []DebitCard      `json:"debit_cards"`
	CreditCards     []CreditCard     `json:"credit_cards"`
}

type CardBlockRequest struct {
	CardLast4 string `json:"card_last4,omitempty"`
	BlockType string `json:"block_type"` // TEMPORARY or PERMANENT
	Confirmed bool   `json:"confirmed"`
}

type CardUnblockRequest struct {
	CardLast4 string `json:"card_last4,omitempty"`
	Confirmed bool   `json:"confirmed"`
}

type DebitControlsRequest struct {
	CardLast4   string `json:"card_last4,omitempty"`
	ECOMEnabled *bool  `json:"ecom_enabled,omitempty"`
	POSEnabled  *bool  `json:"pos_enabled,omitempty"`
	ATMEnabled  *bool  `json:"atm_enabled,omitempty"`
	Confirmed   bool   `json:"confirmed"`
}

type AuditLog struct {
	ID         int64  `json:"id,omitempty"`
	Timestamp  string `json:"timestamp"`
	CIFID      string `json:"cif_id"`
	Intent     string `json:"intent"`
	Confirmed  bool   `json:"confirmed"`
	SystemCall string `json:"system_call"`
	Outcome    string `json:"outcome"`
	ErrorMsg   string `json:"error_msg,omitempty"`
	Escalated  bool   `json:"escalated"`
}
