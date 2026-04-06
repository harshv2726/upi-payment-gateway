package payment

import (
	"time"
)

// Transaction represents a payment transaction
type Transaction struct {
	ID                string     `json:"id" db:"id"`
	FromAccountID     string     `json:"from_account_id" db:"from_account_id"`
	ToAccountID       string     `json:"to_account_id" db:"to_account_id"`
	FromVPA           string     `json:"from_vpa" db:"from_vpa"`
	ToVPA             string     `json:"to_vpa" db:"to_vpa"`
	MerchantID        string     `json:"merchant_id" db:"merchant_id"`
	MerchantName      string     `json:"merchant_name" db:"merchant_name"`
	Amount            float64    `json:"amount" db:"amount"`
	Type              string     `json:"type" db:"type"`     // P2P or P2M
	Status            string     `json:"status" db:"status"` // pending, success, failed, flagged
	IdempotencyKey    string     `json:"idempotency_key" db:"idempotency_key"`
	Reference         string     `json:"reference" db:"reference"`
	FraudFlag         bool       `json:"fraud_flag" db:"fraud_flag"`
	FraudReason       string     `json:"fraud_reason" db:"fraud_reason"`
	SettlementStatus  string     `json:"settlement_status" db:"settlement_status"`
	SettlementBatchID string     `json:"settlement_batch_id" db:"settlement_batch_id"`
	CreatedAt         time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at" db:"updated_at"`
	SettledAt         *time.Time `json:"settled_at,omitempty" db:"settled_at"`
}

// P2PRequest for P2P transfer
type P2PRequest struct {
	FromAccountID  string  `json:"from_account_id"`
	ToAccountID    string  `json:"to_account_id"`
	FromVPA        string  `json:"from_vpa"`
	ToVPA          string  `json:"to_vpa"`
	Amount         float64 `json:"amount"`
	IdempotencyKey string  `json:"idempotency_key"`
	Reference      string  `json:"reference"`
}

// P2MRequest for P2M payment
type P2MRequest struct {
	FromAccountID  string  `json:"from_account_id"`
	FromVPA        string  `json:"from_vpa"`
	MerchantID     string  `json:"merchant_id"`
	MerchantVPA    string  `json:"merchant_vpa"`
	MerchantName   string  `json:"merchant_name"`
	Amount         float64 `json:"amount"`
	IdempotencyKey string  `json:"idempotency_key"`
	Reference      string  `json:"reference"`
}

// TransactionStatus for status check
type TransactionStatus struct {
	ID               string  `json:"id"`
	Status           string  `json:"status"`
	Type             string  `json:"type"`
	Amount           float64 `json:"amount"`
	FraudFlag        bool    `json:"fraud_flag"`
	FraudReason      string  `json:"fraud_reason,omitempty"`
	SettlementStatus string  `json:"settlement_status"`
	Reference        string  `json:"reference"`
}

// IsFinal reports whether a transaction left the async processing path.
func (t TransactionStatus) IsFinal() bool {
	return t.Status == "success" || t.Status == "failed" || t.Status == "flagged"
}

// WebhookSubscription represents a simulated webhook listener.
type WebhookSubscription struct {
	ID        string    `json:"id" db:"id"`
	URL       string    `json:"url" db:"url"`
	EventType string    `json:"event_type" db:"event_type"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

// WebhookDelivery represents a simulated webhook event.
type WebhookDelivery struct {
	ID             string    `json:"id" db:"id"`
	SubscriptionID string    `json:"subscription_id" db:"subscription_id"`
	TransactionID  string    `json:"transaction_id" db:"transaction_id"`
	EventType      string    `json:"event_type" db:"event_type"`
	Payload        string    `json:"payload" db:"payload"`
	Status         string    `json:"status" db:"status"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
}

// SettlementBatch groups merchant transactions for settlement.
type SettlementBatch struct {
	ID               string    `json:"id" db:"id"`
	BatchReference   string    `json:"batch_reference" db:"batch_reference"`
	TransactionCount int       `json:"transaction_count" db:"transaction_count"`
	TotalAmount      float64   `json:"total_amount" db:"total_amount"`
	Status           string    `json:"status" db:"status"`
	CreatedAt        time.Time `json:"created_at" db:"created_at"`
}

type CreateWebhookRequest struct {
	URL       string `json:"url"`
	EventType string `json:"event_type"`
}

type SimulateWebhookRequest struct {
	TransactionID string `json:"transaction_id"`
}

// LedgerEntry is the append-only source of truth for balance changes.
type LedgerEntry struct {
	ID             string     `json:"id" db:"id"`
	TransactionID  string     `json:"transaction_id" db:"transaction_id"`
	AccountID      string     `json:"account_id" db:"account_id"`
	Direction      string     `json:"direction" db:"direction"`
	Amount         float64    `json:"amount" db:"amount"`
	State          string     `json:"state" db:"state"`
	MaterializedAt *time.Time `json:"materialized_at,omitempty" db:"materialized_at"`
	CreatedAt      time.Time  `json:"created_at" db:"created_at"`
}
