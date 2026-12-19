package main

import (
	"flag"
	"fmt"
	"log"
	"os"

	"bank-backend/internal/db"
)

func main() {
	jsonPath := flag.String("json", "data/au_wealth_insurance_kb_json/data/wealth_insurance_combined.json", "path to wealth_insurance_combined.json")
	dbPath := flag.String("db", "data/wealth_kb.db", "path to output SQLite Wealth & Insurance KB database")
	reset := flag.Bool("reset", true, "recreate wealth KB database file before seeding")
	flag.Parse()

	if *reset {
		_ = os.Remove(*dbPath)
		_ = os.Remove(*dbPath + "-wal")
		_ = os.Remove(*dbPath + "-shm")
	}

	conn, err := db.ConnectPath(*dbPath)
	if err != nil {
		log.Fatalf("connect wealth db: %v", err)
	}
	defer conn.Close()

	if err := db.InitWealthSchema(conn); err != nil {
		log.Fatalf("init wealth schema: %v", err)
	}

	stats, err := db.SeedWealthFromJSON(conn, *jsonPath)
	if err != nil {
		log.Fatalf("seed wealth kb: %v", err)
	}

	fmt.Printf(
		"Seeded %s cleanly: products=%d sub_plans=%d fts_indexed=%d\n",
		*dbPath,
		stats.Products,
		stats.SubPlans,
		stats.FTSIndexed,
	)
}
