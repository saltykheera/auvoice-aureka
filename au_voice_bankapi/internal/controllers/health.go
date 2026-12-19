package controllers

import (
	"net/http"
	"time"

	"bank-backend/internal/models"
)

// HealthController handles service health endpoints.
type HealthController struct{}

// NewHealthController creates a HealthController.
func NewHealthController() *HealthController {
	return &HealthController{}
}

// Check returns service health status.
func (h *HealthController) Check(w http.ResponseWriter, r *http.Request) {
	models.WriteJSON(w, http.StatusOK, models.APIResponse{
		Success: true,
		Data: map[string]string{
			"status":    "ok",
			"service":   "mock-bank-backend",
			"timestamp": time.Now().UTC().Format(time.RFC3339),
		},
	})
}
