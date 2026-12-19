package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"bank-backend/internal/db"
)

func main() {
	jsonPath := flag.String("json", "data/au_assets_kb_json/data/assets_combined.json", "path to assets_combined.json")
	dbPath := flag.String("db", "data/assets_kb.db", "path to output SQLite Assets KB database")
	reset := flag.Bool("reset", true, "recreate assets KB database file before seeding")
	flag.Parse()

	if *reset {
		_ = os.Remove(*dbPath)
		_ = os.Remove(*dbPath + "-wal")
		_ = os.Remove(*dbPath + "-shm")
	}

	conn, err := db.ConnectPath(*dbPath)
	if err != nil {
		log.Fatalf("connect assets db: %v", err)
	}
	defer conn.Close()

	if err := db.InitAssetsSchema(conn); err != nil {
		log.Fatalf("init assets schema: %v", err)
	}

	stats, err := db.SeedAssetsFromJSON(conn, *jsonPath)
	if err != nil {
		log.Fatalf("seed assets kb: %v", err)
	}

	fmt.Printf(
		"Seeded %s cleanly: loan_products=%d sub_products=%d fts_indexed=%d\n",
		*dbPath,
		stats.LoanProducts,
		stats.SubProducts,
		stats.FTSIndexed,
	)
}
