package main

import (
	"flag"
	"fmt"
	"log"

	"bank-backend/internal/db"
)

func main() {
	dataDir := flag.String("data", "data", "directory containing source CSV files")
	dbPath := flag.String("db", "bank.db", "path to local SQLite database file")
	reset := flag.Bool("reset", false, "clear existing rows before importing CSV data")
	flag.Parse()

	conn, err := db.ConnectPath(*dbPath)
	if err != nil {
		log.Fatalf("connect db: %v", err)
	}
	defer conn.Close()

	if err := db.InitSchema(conn); err != nil {
		log.Fatalf("init schema: %v", err)
	}

	stats, err := db.SeedFromCSVDir(conn, *dataDir, *reset)
	if err != nil {
		log.Fatalf("seed csv data: %v", err)
	}

	fmt.Printf(
		"Seeded %s cleanly: card_mappings=%d customers=%d savings_accounts=%d fixed_deposits=%d loans=%d debit_cards=%d credit_cards=%d transactions=%d\n",
		*dbPath,
		stats.CardMappings,
		stats.Customers,
		stats.SavingsAccounts,
		stats.FixedDeposits,
		stats.Loans,
		stats.DebitCards,
		stats.CreditCards,
		stats.Transactions,
	)
}
