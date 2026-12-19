package control

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"net/http"
	"strings"
	"sync"
	"time"

	"bank-backend/internal/models"
)

type contextKey string

const cifContextKey contextKey = "authenticated_cif_id"

// SessionStore manages authenticated customer sessions in the control layer.
type SessionStore struct {
	mu       sync.RWMutex
	sessions map[string]string // token -> cif_id
}

func NewSessionStore() *SessionStore {
	return &SessionStore{sessions: make(map[string]string)}
}

// IssueToken creates a new session token for an authenticated customer.
func (s *SessionStore) IssueToken(cifID string) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)
	s.mu.Lock()
	s.sessions[token] = cifID
	s.mu.Unlock()
	return token, nil
}

// ValidateToken returns the cif_id for a valid token.
func (s *SessionStore) ValidateToken(token string) (string, bool) {
	s.mu.RLock()
	cifID, ok := s.sessions[token]
	s.mu.RUnlock()
	return cifID, ok
}

// RequireAuth enforces authentication and prevents cross-customer data access.
func (s *SessionStore) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			models.WriteJSON(w, http.StatusUnauthorized, models.APIResponse{
				Success: false,
				Error:   "authentication required: missing Bearer token",
			})
			return
		}

		token := strings.TrimPrefix(authHeader, "Bearer ")
		cifID, ok := s.ValidateToken(token)
		if !ok {
			models.WriteJSON(w, http.StatusUnauthorized, models.APIResponse{
				Success: false,
				Error:   "invalid or expired session token",
			})
			return
		}

		if pathCIF := r.PathValue("cif_id"); pathCIF != "" && pathCIF != cifID {
			models.WriteJSON(w, http.StatusForbidden, models.APIResponse{
				Success: false,
				Error:   "forbidden: cannot access another customer's data",
			})
			return
		}

		ctx := context.WithValue(r.Context(), cifContextKey, cifID)
		next(w, r.WithContext(ctx))
	}
}

// AuthenticatedCIF extracts the authenticated cif_id from request context.
func AuthenticatedCIF(r *http.Request) string {
	val, _ := r.Context().Value(cifContextKey).(string)
	return val
}

// RecordAudit writes an immutable audit entry to SQLite.
func RecordAudit(conn *sql.DB, entry models.AuditLog) {
	if entry.Timestamp == "" {
		entry.Timestamp = time.Now().UTC().Format(time.RFC3339)
	}
	confirmedInt := 0
	if entry.Confirmed {
		confirmedInt = 1
	}
	escalatedInt := 0
	if entry.Escalated {
		escalatedInt = 1
	}
	_, _ = conn.Exec(
		`INSERT INTO audit_logs (timestamp, cif_id, intent, confirmed, system_call, outcome, error_msg, escalated)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		entry.Timestamp, entry.CIFID, entry.Intent, confirmedInt, entry.SystemCall, entry.Outcome, entry.ErrorMsg, escalatedInt,
	)
}
