package routes

import (
	"database/sql"
	"log/slog"
	"net/http"

	"bank-backend/internal/control"
	"bank-backend/internal/controllers"
	"bank-backend/internal/middleware"
)

// NewRouter wires all HTTP routes and global middleware.
func NewRouter(logger *slog.Logger, conn, ratesConn, kbConn, assetsConn, wealthConn *sql.DB, openapiSpec []byte) http.Handler {
	mux := http.NewServeMux()
	sessions := control.NewSessionStore()

	healthCtrl := controllers.NewHealthController()
	dbCheckCtrl := controllers.NewDBCheckController(conn, ratesConn, kbConn, assetsConn, wealthConn)
	docsCtrl := controllers.NewDocsController(openapiSpec)
	authCtrl := controllers.NewAuthController(conn, sessions)
	custCtrl := controllers.NewCustomerController(conn)
	cardsCtrl := controllers.NewCardsController(conn)
	ratesCtrl := controllers.NewRatesController(ratesConn)
	ccKBCtrl := controllers.NewCreditCardKBController(ratesConn)
	kbCtrl := controllers.NewKBController(kbConn)
	assetsCtrl := controllers.NewAssetsController(assetsConn)
	wealthCtrl := controllers.NewWealthController(wealthConn)
	auditCtrl := controllers.NewAuditController(conn)

	// Public / Ops / Docs
	mux.HandleFunc("GET /health", healthCtrl.Check)
	mux.HandleFunc("GET /docs", docsCtrl.SwaggerUI)
	mux.HandleFunc("GET /docs/", docsCtrl.SwaggerUI)
	mux.HandleFunc("GET /openapi.yaml", docsCtrl.OpenAPIYAML)
	mux.HandleFunc("GET /api/v1/db-check", dbCheckCtrl.Check)
	mux.HandleFunc("POST /api/v1/auth/verify", authCtrl.Verify)

	// Public Rates & Charges Reference (from rate_at_glance.db)
	mux.HandleFunc("GET /api/v1/rates/meta", ratesCtrl.Meta)
	mux.HandleFunc("GET /api/v1/rates/search", ratesCtrl.Search)
	mux.HandleFunc("GET /api/v1/rates/savings/variants", ratesCtrl.SavingsVariants)
	mux.HandleFunc("GET /api/v1/rates/savings/interest", ratesCtrl.SavingsInterest)
	mux.HandleFunc("GET /api/v1/rates/fd", ratesCtrl.FDRates)
	mux.HandleFunc("GET /api/v1/rates/fcnr", ratesCtrl.FCNRRates)
	mux.HandleFunc("GET /api/v1/rates/loans", ratesCtrl.LoanRates)
	mux.HandleFunc("GET /api/v1/rates/lockers", ratesCtrl.LockerCharges)
	mux.HandleFunc("GET /api/v1/rates/credit-cards", ratesCtrl.CreditCardProducts)
	mux.HandleFunc("GET /api/v1/rates/debit-cards", ratesCtrl.DebitCardProducts)
	mux.HandleFunc("GET /api/v1/rates/transfers", ratesCtrl.TransferCharges)
	mux.HandleFunc("GET /api/v1/rates/charges", ratesCtrl.ServiceCharges)

	// Credit Card Structured Knowledge Base (in rate_at_glance.db)
	mux.HandleFunc("GET /api/v1/credit-cards/details", ccKBCtrl.Details)
	mux.HandleFunc("GET /api/v1/credit-cards/search", ccKBCtrl.Search)

	// Public CASA + TD Knowledge Base (from casa_td_kb.db)
	mux.HandleFunc("GET /api/v1/kb/products", kbCtrl.ListProducts)
	mux.HandleFunc("GET /api/v1/kb/products/{id}", kbCtrl.GetProduct)
	mux.HandleFunc("GET /api/v1/kb/search", kbCtrl.Search)
	mux.HandleFunc("GET /api/v1/kb/compare", kbCtrl.Compare)
	mux.HandleFunc("GET /api/v1/kb/category/{category}", kbCtrl.CategoryOverview)
	mux.HandleFunc("GET /api/v1/kb/flags", kbCtrl.Flags)

	// Public Assets (Loans) Knowledge Base (from assets_kb.db)
	mux.HandleFunc("GET /api/v1/assets/products", assetsCtrl.FilterProducts)
	mux.HandleFunc("GET /api/v1/assets/products/{id}", assetsCtrl.GetProduct)
	mux.HandleFunc("GET /api/v1/assets/search", assetsCtrl.Search)

	// Public Wealth, Investments & Insurance KB (from wealth_kb.db)
	mux.HandleFunc("GET /api/v1/wealth/products/{id}", wealthCtrl.GetProduct)
	mux.HandleFunc("GET /api/v1/wealth/search", wealthCtrl.Search)

	// Protected Customer Reads (Bearer token + matching cif_id)
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/context", sessions.RequireAuth(custCtrl.Context))
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/accounts", sessions.RequireAuth(custCtrl.Accounts))
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/accounts/{account_ref}/transactions", sessions.RequireAuth(custCtrl.AccountTransactions))
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/transactions", sessions.RequireAuth(custCtrl.Transactions))
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/fd", sessions.RequireAuth(custCtrl.FixedDeposits))
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/loans", sessions.RequireAuth(custCtrl.Loans))
	mux.HandleFunc("GET /api/v1/customers/{cif_id}/cards", sessions.RequireAuth(custCtrl.Cards))

	// Protected Customer Card Control Actions (Bearer token + matching cif_id + confirmed: true)
	mux.HandleFunc("PATCH /api/v1/customers/{cif_id}/debit-cards/controls", sessions.RequireAuth(cardsCtrl.UpdateDebitControls))
	mux.HandleFunc("POST /api/v1/customers/{cif_id}/debit-cards/block", sessions.RequireAuth(cardsCtrl.BlockDebitCard))
	mux.HandleFunc("POST /api/v1/customers/{cif_id}/debit-cards/unblock", sessions.RequireAuth(cardsCtrl.UnblockDebitCard))
	mux.HandleFunc("POST /api/v1/customers/{cif_id}/credit-cards/block", sessions.RequireAuth(cardsCtrl.BlockCreditCard))
	mux.HandleFunc("POST /api/v1/customers/{cif_id}/credit-cards/unblock", sessions.RequireAuth(cardsCtrl.UnblockCreditCard))

	// Audit & Reporting
	mux.HandleFunc("POST /api/v1/audit/logs", auditCtrl.CreateLog)
	mux.HandleFunc("GET /api/v1/audit/logs", auditCtrl.ListLogs)

	var handler http.Handler = mux
	handler = middleware.RequestLogger(logger, handler)
	handler = middleware.Recover(logger, handler)
	return handler
}
