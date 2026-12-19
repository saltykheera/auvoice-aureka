package main

import (
	"flag"
	"fmt"
	"log"

	"bank-backend/internal/db"
)

func main() {
	dbPath := flag.String("db", "data/rate_at_glance.db", "path to rate_at_glance.db")
	flag.Parse()

	conn, err := db.ConnectPath(*dbPath)
	if err != nil {
		log.Fatalf("connect rates db: %v", err)
	}
	defer conn.Close()

	if err := db.InitCreditCardKBSchema(conn); err != nil {
		log.Fatalf("init credit card kb schema: %v", err)
	}

	if err := db.SeedLaksyaCreditCardKB(conn); err != nil {
		log.Fatalf("seed AU Laksya credit card kb: %v", err)
	}

	fmt.Printf("Seeded credit_card_kb and credit_card_kb_fts cleanly in %s (AU Laksya Credit Card id=25)\n", *dbPath)
}
