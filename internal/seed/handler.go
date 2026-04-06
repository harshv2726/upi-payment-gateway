package seed

import (
	"net/http"
	"time"
	"upi-gateway/internal/common"
)

type userSeed struct {
	ID    string
	Name  string
	Phone string
	Email string
}

type accountSeed struct {
	ID            string
	UserID        string
	AccountNumber string
	IFSC          string
	Label         string
	Balance       float64
}

type vpaSeed struct {
	ID        string
	UserID    string
	AccountID string
	VPA       string
}

var users = []userSeed{
	{ID: "user-alice", Name: "Alice Sharma", Phone: "9999000001", Email: "alice@example.com"},
	{ID: "user-bob", Name: "Bob Mehta", Phone: "9999000002", Email: "bob@example.com"},
	{ID: "user-merchant", Name: "Fresh Mart", Phone: "9999000003", Email: "merchant@example.com"},
}

var accounts = []accountSeed{
	{ID: "acc-alice", UserID: "user-alice", AccountNumber: "100000000001", IFSC: "HDFC0001001", Label: "primary", Balance: 5000},
	{ID: "acc-bob", UserID: "user-bob", AccountNumber: "100000000002", IFSC: "ICIC0001002", Label: "primary", Balance: 2200},
	{ID: "acc-merchant", UserID: "user-merchant", AccountNumber: "100000000003", IFSC: "SBIN0001003", Label: "merchant", Balance: 10000},
}

var vpas = []vpaSeed{
	{ID: "vpa-alice", UserID: "user-alice", AccountID: "acc-alice", VPA: "alice@upi"},
	{ID: "vpa-bob", UserID: "user-bob", AccountID: "acc-bob", VPA: "bob@upi"},
	{ID: "vpa-merchant", UserID: "user-merchant", AccountID: "acc-merchant", VPA: "freshmart@upi"},
}

// Handler seeds predictable development data.
type Handler struct{}

// NewHandler creates a new seed handler.
func NewHandler() *Handler {
	return &Handler{}
}

// HandleSeed creates predictable users, accounts, and VPAs for local testing.
func (h *Handler) HandleSeed(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		common.JSONResponse(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}

	now := time.Now()

	for _, user := range users {
		query := `INSERT INTO users (id, name, phone, email, created_at) VALUES (?, ?, ?, ?, ?)` + common.InsertIgnoreClause("id")
		if _, err := common.DB.Exec(
			common.Rebind(query),
			user.ID,
			user.Name,
			user.Phone,
			user.Email,
			now,
		); err != nil {
			common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	for _, account := range accounts {
		query := `INSERT INTO bank_accounts (id, user_id, account_number, ifsc, label, status, balance, created_at) VALUES (?, ?, ?, ?, ?, 'active', ?, ?)` + common.InsertIgnoreClause("id")
		if _, err := common.DB.Exec(
			common.Rebind(query),
			account.ID,
			account.UserID,
			account.AccountNumber,
			account.IFSC,
			account.Label,
			account.Balance,
			now,
		); err != nil {
			common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	for _, vpa := range vpas {
		query := `INSERT INTO vpas (id, user_id, account_id, vpa, status, created_at) VALUES (?, ?, ?, ?, 'active', ?)` + common.InsertIgnoreClause("id")
		if _, err := common.DB.Exec(
			common.Rebind(query),
			vpa.ID,
			vpa.UserID,
			vpa.AccountID,
			vpa.VPA,
			now,
		); err != nil {
			common.JSONResponse(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
	}

	common.JSONResponse(w, http.StatusOK, map[string]interface{}{
		"message":  "seed data loaded",
		"users":    users,
		"accounts": accounts,
		"vpas":     vpas,
	})
}
