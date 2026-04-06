package account

import (
	"time"
)

// User represents a user in the system
type User struct {
	ID        string    `json:"id" db:"id"`
	Name      string    `json:"name" db:"name"`
	Phone     string    `json:"phone" db:"phone"`
	Email     string    `json:"email" db:"email"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

// BankAccount represents a bank account
type BankAccount struct {
	ID            string    `json:"id" db:"id"`
	UserID        string    `json:"user_id" db:"user_id"`
	AccountNumber string    `json:"account_number" db:"account_number"` // Encrypted
	IFSC          string    `json:"ifsc" db:"ifsc"`
	Label         string    `json:"label" db:"label"`
	Status        string    `json:"status" db:"status"`
	Balance       float64   `json:"balance" db:"balance"`
	CreatedAt     time.Time `json:"created_at" db:"created_at"`
}

// VPA represents a Virtual Payment Address
type VPA struct {
	ID        string    `json:"id" db:"id"`
	UserID    string    `json:"user_id" db:"user_id"`
	AccountID string    `json:"account_id" db:"account_id"`
	VPA       string    `json:"vpa" db:"vpa"` // e.g., user@bank
	Status    string    `json:"status" db:"status"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

// CreateAccountRequest for creating a bank account
type CreateAccountRequest struct {
	UserID        string  `json:"user_id"`
	AccountNumber string  `json:"account_number"`
	IFSC          string  `json:"ifsc"`
	Label         string  `json:"label"`
	Balance       float64 `json:"balance"`
}

// CreateVPARequest for creating a VPA
type CreateVPARequest struct {
	UserID    string `json:"user_id"`
	AccountID string `json:"account_id"`
	VPA       string `json:"vpa"`
}

// AdjustBalanceRequest updates an account balance for admin simulation flows.
type AdjustBalanceRequest struct {
	AccountID string  `json:"account_id"`
	Amount    float64 `json:"amount"`
	Reason    string  `json:"reason"`
}
