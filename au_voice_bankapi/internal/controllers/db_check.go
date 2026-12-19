package controllers

import (
	"database/sql"
	"net/http"

	"bank-backend/internal/models"
)

// DBCheckController verifies connectivity to local SQLite databases.
type DBCheckController struct {
	db       *sql.DB
	ratesDB  *sql.DB
	kbDB     *sql.DB
	assetsDB *sql.DB
	wealthDB *sql.DB
}

// NewDBCheckController creates a DBCheckController using the shared DB pools.
func NewDBCheckController(db, ratesDB, kbDB, assetsDB, wealthDB *sql.DB) *DBCheckController {
	return &DBCheckController{db: db, ratesDB: ratesDB, kbDB: kbDB, assetsDB: assetsDB, wealthDB: wealthDB}
}

// Check runs a simple SELECT 1 against local SQLite and checks auxiliary DBs.
func (d *DBCheckController) Check(w http.ResponseWriter, r *http.Request) {
	if d.db == nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "database connection is not initialized",
		})
		return
	}

	var result int
	if err := d.db.QueryRowContext(r.Context(), "SELECT 1").Scan(&result); err != nil {
		models.WriteJSON(w, http.StatusServiceUnavailable, models.APIResponse{
			Success: false,
			Error:   "sqlite query failed: " + err.Error(),
		})
		return
	}

	checkAux := func(conn *sql.DB) string {
		if conn == nil {
			return "unavailable"
		}
		var v int
		if err := conn.QueryRowContext(r.Context(), "SELECT 1").Scan(&v); err == nil {
			return "connected"
		}
		return "unavailable"
	}

	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]any{
			"db":        "connected",
			"rates_db":  checkAux(d.ratesDB),
			"kb_db":     checkAux(d.kbDB),
			"assets_db": checkAux(d.assetsDB),
			"wealth_db": checkAux(d.wealthDB),
			"result":    result,
		},
	})
}
