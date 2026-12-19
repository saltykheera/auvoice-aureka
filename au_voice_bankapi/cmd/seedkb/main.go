package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"bank-backend/internal/db"
)

func main() {
	jsonPath := flag.String("json", "data/au_casa_td_kb_json/data/catalog_combined.json", "path to catalog_combined.json")
	dbPath := flag.String("db", "data/casa_td_kb.db", "path to output SQLite KB database")
	reset := flag.Bool("reset", true, "recreate KB database file before seeding")
	flag.Parse()

	if *reset {
		_ = os.Remove(*dbPath)
		_ = os.Remove(*dbPath + "-wal")
		_ = os.Remove(*dbPath + "-shm")
	}

	conn, err := db.ConnectPath(*dbPath)
	if err != nil {
		log.Fatalf("connect kb db: %v", err)
	}
	defer conn.Close()

	if err := db.InitKBSchema(conn); err != nil {
		log.Fatalf("init kb schema: %v", err)
	}

	stats, err := db.SeedKBFromJSON(conn, *jsonPath)
	if err != nil {
		log.Fatalf("seed kb: %v", err)
	}

	fmt.Printf(
		"Seeded %s cleanly: savings_accounts=%d current_accounts=%d term_deposits=%d flags=%d fts_indexed=%d\n",
		*dbPath,
		stats.SavingsAccounts,
		stats.CurrentAccounts,
		stats.TermDeposits,
		stats.DataQualityFlags,
		stats.FTSIndexed,
	)
}
