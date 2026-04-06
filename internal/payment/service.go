package payment

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"upi-gateway/internal/common"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

const (
	transactionTypeP2P = "P2P"
	transactionTypeP2M = "P2M"
	statusPending      = "pending"
	statusProcessing   = "processing"
	statusSuccess      = "success"
	statusFailed       = "failed"
	statusFlagged      = "flagged"

	acceptedQueueName    = "queue:payments:accepted"
	materializeQueueName = "queue:payments:materialize"
	idempotencyTTL       = 24 * time.Hour
	accountLockTTL       = 5 * time.Second
	materializeBatchSize = 128
)

// Config controls payment execution behavior.
type Config struct {
	WorkerCount int
}

// Service handles payment business logic.
type Service struct {
	repo         *Repository
	fraudTracker *fraudTracker
	stop         chan struct{}
	wg           sync.WaitGroup
}

// NewService creates a new payment service.
func NewService(repo *Repository, cfg Config) *Service {
	service := &Service{
		repo:         repo,
		fraudTracker: newFraudTracker(2 * time.Minute),
		stop:         make(chan struct{}),
	}

	workerCount := cfg.WorkerCount
	if workerCount <= 0 {
		workerCount = 16
	}
	for i := 0; i < workerCount; i++ {
		service.wg.Add(2)
		go service.redisAcceptedWorker()
		go service.redisMaterializeWorker()
	}

	return service
}

// Close waits for async workers to stop.
func (s *Service) Close() {
	close(s.stop)
	s.wg.Wait()
}

// ProcessP2P processes a P2P transfer.
func (s *Service) ProcessP2P(req P2PRequest) (*Transaction, error) {
	if req.Amount <= 0 {
		return nil, errors.New("invalid amount")
	}
	if req.IdempotencyKey == "" {
		return nil, errors.New("missing idempotency_key")
	}

	fromAccountID, toAccountID, fromVPA, toVPA, err := s.resolveP2PParticipants(req)
	if err != nil {
		return nil, err
	}

	tx := s.newTransaction(req.IdempotencyKey, req.Reference, req.Amount, transactionTypeP2P)
	tx.FromAccountID = fromAccountID
	tx.ToAccountID = toAccountID
	tx.FromVPA = fromVPA
	tx.ToVPA = toVPA
	tx.SettlementStatus = "not_applicable"

	if flagged, reason, err := s.evaluateFraud(tx); err != nil {
		return nil, err
	} else if flagged {
		tx.Status = statusFlagged
		tx.FraudFlag = true
		tx.FraudReason = reason
		if err := s.repo.CreateTransaction(tx); err != nil {
			s.releaseIdempotencyReservation(req.IdempotencyKey)
			return nil, err
		}
		return tx, nil
	}

	if existing, acquired, err := s.reserveIdempotency(req.IdempotencyKey, tx); err != nil {
		return nil, err
	} else if !acquired {
		return existing, nil
	}

	tx.Status = statusPending
	if err := s.repo.CreateTransaction(tx); err != nil {
		if errors.Is(err, errDuplicateIdempotency) {
			return s.repo.GetTransactionByIdempotencyKey(req.IdempotencyKey)
		}
		s.releaseIdempotencyReservation(req.IdempotencyKey)
		return nil, err
	}
	if err := s.enqueue(tx); err != nil {
		if markErr := s.repo.MarkTransactionFailed(tx.ID, err.Error(), tx.SettlementStatus); markErr != nil {
			return nil, markErr
		}
		tx.Status = statusFailed
		tx.FraudReason = err.Error()
		return tx, nil
	}
	return tx, nil
}

// ProcessP2M processes a merchant payment.
func (s *Service) ProcessP2M(req P2MRequest) (*Transaction, error) {
	if req.Amount <= 0 {
		return nil, errors.New("invalid amount")
	}
	if req.IdempotencyKey == "" {
		return nil, errors.New("missing idempotency_key")
	}

	fromAccountID, merchantAccountID, fromVPA, merchantVPA, err := s.resolveP2MParticipants(req)
	if err != nil {
		return nil, err
	}

	tx := s.newTransaction(req.IdempotencyKey, req.Reference, req.Amount, transactionTypeP2M)
	tx.FromAccountID = fromAccountID
	tx.ToAccountID = merchantAccountID
	tx.FromVPA = fromVPA
	tx.ToVPA = merchantVPA
	tx.MerchantID = merchantAccountID
	tx.MerchantName = strings.TrimSpace(req.MerchantName)
	tx.SettlementStatus = "pending"

	if flagged, reason, err := s.evaluateFraud(tx); err != nil {
		return nil, err
	} else if flagged {
		tx.Status = statusFlagged
		tx.FraudFlag = true
		tx.FraudReason = reason
		tx.SettlementStatus = "blocked"
		if err := s.repo.CreateTransaction(tx); err != nil {
			s.releaseIdempotencyReservation(req.IdempotencyKey)
			return nil, err
		}
		return tx, nil
	}

	if existing, acquired, err := s.reserveIdempotency(req.IdempotencyKey, tx); err != nil {
		return nil, err
	} else if !acquired {
		return existing, nil
	}

	tx.Status = statusPending
	if err := s.repo.CreateTransaction(tx); err != nil {
		if errors.Is(err, errDuplicateIdempotency) {
			return s.repo.GetTransactionByIdempotencyKey(req.IdempotencyKey)
		}
		s.releaseIdempotencyReservation(req.IdempotencyKey)
		return nil, err
	}
	if err := s.enqueue(tx); err != nil {
		if markErr := s.repo.MarkTransactionFailed(tx.ID, err.Error(), "cancelled"); markErr != nil {
			return nil, markErr
		}
		tx.Status = statusFailed
		tx.FraudReason = err.Error()
		tx.SettlementStatus = "cancelled"
		return tx, nil
	}
	return tx, nil
}

// GetTransactionStatus gets transaction status.
func (s *Service) GetTransactionStatus(id string) (*TransactionStatus, error) {
	tx, err := s.repo.GetTransaction(id)
	if err != nil {
		return nil, err
	}

	return &TransactionStatus{
		ID:               tx.ID,
		Status:           tx.Status,
		Type:             tx.Type,
		Amount:           tx.Amount,
		FraudFlag:        tx.FraudFlag,
		FraudReason:      tx.FraudReason,
		SettlementStatus: tx.SettlementStatus,
		Reference:        tx.Reference,
	}, nil
}

// CreateWebhookSubscription registers a simulated webhook listener.
func (s *Service) CreateWebhookSubscription(req CreateWebhookRequest) (*WebhookSubscription, error) {
	if strings.TrimSpace(req.URL) == "" {
		return nil, errors.New("missing url")
	}
	eventType := strings.TrimSpace(req.EventType)
	if eventType == "" {
		eventType = "transaction.updated"
	}

	subscription := &WebhookSubscription{
		ID:        uuid.New().String(),
		URL:       req.URL,
		EventType: eventType,
		CreatedAt: time.Now(),
	}
	if err := s.repo.CreateWebhookSubscription(subscription); err != nil {
		return nil, err
	}
	return subscription, nil
}

// ListWebhookSubscriptions returns registered webhook listeners.
func (s *Service) ListWebhookSubscriptions() ([]WebhookSubscription, error) {
	return s.repo.ListWebhookSubscriptions()
}

// SimulateWebhookFanout records fake webhook deliveries for a transaction.
func (s *Service) SimulateWebhookFanout(req SimulateWebhookRequest) ([]WebhookDelivery, error) {
	if req.TransactionID == "" {
		return nil, errors.New("missing transaction_id")
	}

	transaction, err := s.repo.GetTransaction(req.TransactionID)
	if err != nil {
		return nil, err
	}
	subscriptions, err := s.repo.ListWebhookSubscriptions()
	if err != nil {
		return nil, err
	}

	payloadBytes, err := json.Marshal(map[string]interface{}{
		"event_type":  "transaction.updated",
		"transaction": transaction,
	})
	if err != nil {
		return nil, err
	}

	deliveries := make([]WebhookDelivery, 0, len(subscriptions))
	for _, subscription := range subscriptions {
		if subscription.EventType != "transaction.updated" && subscription.EventType != transaction.Status {
			continue
		}

		delivery := WebhookDelivery{
			ID:             uuid.New().String(),
			SubscriptionID: subscription.ID,
			TransactionID:  transaction.ID,
			EventType:      "transaction.updated",
			Payload:        string(payloadBytes),
			Status:         "delivered",
			CreatedAt:      time.Now(),
		}
		if err := s.repo.CreateWebhookDelivery(&delivery); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, delivery)
	}

	return deliveries, nil
}

// ListWebhookDeliveries returns simulated webhook history.
func (s *Service) ListWebhookDeliveries(transactionID string) ([]WebhookDelivery, error) {
	return s.repo.ListWebhookDeliveries(transactionID)
}

// RunSettlementBatch settles pending successful merchant payments.
func (s *Service) RunSettlementBatch() (*SettlementBatch, []Transaction, error) {
	transactions, err := s.repo.ListPendingSettlementTransactions()
	if err != nil {
		return nil, nil, err
	}
	if len(transactions) == 0 {
		return nil, nil, errors.New("no pending merchant transactions to settle")
	}

	totalAmount := 0.0
	transactionIDs := make([]string, 0, len(transactions))
	for _, tx := range transactions {
		totalAmount += tx.Amount
		transactionIDs = append(transactionIDs, tx.ID)
	}

	now := time.Now()
	batch := &SettlementBatch{
		ID:               uuid.New().String(),
		BatchReference:   fmt.Sprintf("SETTLEMENT-%s", now.Format("20060102150405")),
		TransactionCount: len(transactions),
		TotalAmount:      totalAmount,
		Status:           "completed",
		CreatedAt:        now,
	}

	if err := s.repo.CreateSettlementBatch(batch); err != nil {
		return nil, nil, err
	}
	if err := s.repo.MarkTransactionsSettled(batch.ID, transactionIDs, now); err != nil {
		return nil, nil, err
	}

	for i := range transactions {
		transactions[i].SettlementStatus = "settled"
		transactions[i].SettlementBatchID = batch.ID
		transactions[i].SettledAt = &now
	}

	return batch, transactions, nil
}

// ListSettlementBatches returns batch history.
func (s *Service) ListSettlementBatches() ([]SettlementBatch, error) {
	return s.repo.ListSettlementBatches()
}

func (s *Service) resolveP2PParticipants(req P2PRequest) (string, string, string, string, error) {
	fromAccountID := req.FromAccountID
	toAccountID := req.ToAccountID
	fromVPA := req.FromVPA
	toVPA := req.ToVPA

	if fromAccountID == "" || toAccountID == "" {
		handles := make([]string, 0, 2)
		if fromAccountID == "" {
			if req.FromVPA == "" {
				return "", "", "", "", errors.New("payer account not found")
			}
			handles = append(handles, req.FromVPA)
		}
		if toAccountID == "" {
			if req.ToVPA == "" {
				return "", "", "", "", errors.New("beneficiary account not found")
			}
			handles = append(handles, req.ToVPA)
		}

		vpas, err := s.repo.ResolveVPAs(handles...)
		if err != nil {
			return "", "", "", "", err
		}
		if fromAccountID == "" {
			record, ok := vpas[req.FromVPA]
			if !ok {
				return "", "", "", "", errors.New("payer account not found")
			}
			fromAccountID = record.AccountID
			fromVPA = record.VPA
		}
		if toAccountID == "" {
			record, ok := vpas[req.ToVPA]
			if !ok {
				return "", "", "", "", errors.New("beneficiary account not found")
			}
			toAccountID = record.AccountID
			toVPA = record.VPA
		}
	}

	if req.FromVPA != "" {
		fromVPA = req.FromVPA
	}
	if req.ToVPA != "" {
		toVPA = req.ToVPA
	}

	return fromAccountID, toAccountID, fromVPA, toVPA, nil
}

func (s *Service) resolveP2MParticipants(req P2MRequest) (string, string, string, string, error) {
	fromAccountID := req.FromAccountID
	merchantAccountID := req.MerchantID
	fromVPA := req.FromVPA
	merchantVPA := req.MerchantVPA

	if fromAccountID == "" || merchantAccountID == "" {
		handles := make([]string, 0, 2)
		if fromAccountID == "" {
			if req.FromVPA == "" {
				return "", "", "", "", errors.New("payer account not found")
			}
			handles = append(handles, req.FromVPA)
		}
		if merchantAccountID == "" {
			if req.MerchantVPA == "" {
				return "", "", "", "", errors.New("merchant account not found")
			}
			handles = append(handles, req.MerchantVPA)
		}

		vpas, err := s.repo.ResolveVPAs(handles...)
		if err != nil {
			return "", "", "", "", err
		}
		if fromAccountID == "" {
			record, ok := vpas[req.FromVPA]
			if !ok {
				return "", "", "", "", errors.New("payer account not found")
			}
			fromAccountID = record.AccountID
			fromVPA = record.VPA
		}
		if merchantAccountID == "" {
			record, ok := vpas[req.MerchantVPA]
			if !ok {
				return "", "", "", "", errors.New("merchant account not found")
			}
			merchantAccountID = record.AccountID
			merchantVPA = record.VPA
		}
	}

	if req.FromVPA != "" {
		fromVPA = req.FromVPA
	}
	if req.MerchantVPA != "" {
		merchantVPA = req.MerchantVPA
	}

	return fromAccountID, merchantAccountID, fromVPA, merchantVPA, nil
}

func (s *Service) newTransaction(idempotencyKey, reference string, amount float64, txType string) *Transaction {
	now := time.Now()
	return &Transaction{
		ID:               uuid.New().String(),
		Amount:           amount,
		Type:             txType,
		Status:           statusSuccess,
		IdempotencyKey:   idempotencyKey,
		Reference:        strings.TrimSpace(reference),
		CreatedAt:        now,
		UpdatedAt:        now,
		SettlementStatus: "not_applicable",
	}
}

func (s *Service) evaluateFraud(tx *Transaction) (bool, string, error) {
	if tx.FromAccountID == tx.ToAccountID {
		return true, "self transfer blocked", nil
	}
	if tx.Amount >= 100000 {
		return true, "amount exceeds single transaction threshold", nil
	}

	if s.fraudTracker.ShouldFlag(tx.FromAccountID, time.Now()) {
		return true, "too many transactions in a short window", nil
	}

	return false, "", nil
}

func (s *Service) enqueue(tx *Transaction) error {
	payload, err := json.Marshal(tx)
	if err != nil {
		return err
	}
	return common.RedisClient.LPush(common.RedisContext(), acceptedQueueName, payload).Err()
}

func (s *Service) enqueueMaterialization(transactionID string) error {
	return common.RedisClient.LPush(common.RedisContext(), materializeQueueName, transactionID).Err()
}

func (s *Service) redisAcceptedWorker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stop:
			return
		default:
		}

		item, err := common.RedisClient.BRPop(common.RedisContext(), time.Second, acceptedQueueName).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			log.Printf("redis accepted worker error: %v", err)
			continue
		}
		if len(item) != 2 {
			continue
		}

		var tx Transaction
		if err := json.Unmarshal([]byte(item[1]), &tx); err != nil {
			log.Printf("redis accepted worker payload error: %v", err)
			continue
		}
		s.processAcceptedTransaction(&tx)
	}
}

func (s *Service) redisMaterializeWorker() {
	defer s.wg.Done()
	for {
		select {
		case <-s.stop:
			return
		default:
		}

		item, err := common.RedisClient.BRPop(common.RedisContext(), time.Second, materializeQueueName).Result()
		if errors.Is(err, redis.Nil) {
			continue
		}
		if err != nil {
			log.Printf("redis materialize worker error: %v", err)
			continue
		}
		if len(item) != 2 {
			continue
		}

		s.processMaterializationBatch(s.collectRedisMaterializationBatch(item[1]))
	}
}

func (s *Service) processAcceptedTransaction(tx *Transaction) {
	unlock, err := s.acquireAccountLock(tx.FromAccountID)
	if err != nil {
		_ = s.repo.MarkTransactionFailed(tx.ID, err.Error(), settlementStatusOnFailure(tx))
		return
	}
	if unlock != nil {
		defer unlock()
	}

	if err := s.repo.AppendLedgerEntries(tx); err != nil {
		if errors.Is(err, errQueuedRejected) {
			return
		}
		_ = s.repo.MarkTransactionFailed(tx.ID, err.Error(), settlementStatusOnFailure(tx))
		return
	}
	if err := s.enqueueMaterialization(tx.ID); err != nil {
		_ = s.repo.MarkLedgerDiscarded(tx.ID)
		_ = s.repo.MarkTransactionFailed(tx.ID, err.Error(), settlementStatusOnFailure(tx))
	}
}

func (s *Service) processMaterialization(transactionID string) {
	s.processMaterializationBatch([]string{transactionID})
}

func (s *Service) processMaterializationBatch(transactionIDs []string) {
	if len(transactionIDs) == 0 {
		return
	}

	if err := s.repo.MaterializeTransactions(transactionIDs); err != nil {
		if errors.Is(err, errQueuedRejected) {
			return
		}
		log.Printf("materialization batch failed for %d transactions: %v", len(transactionIDs), err)
		for _, transactionID := range transactionIDs {
			tx, txErr := s.repo.GetTransaction(transactionID)
			if txErr == nil {
				_ = s.repo.MarkLedgerDiscarded(transactionID)
				_ = s.repo.MarkTransactionFailed(transactionID, err.Error(), settlementStatusOnFailure(tx))
			}
		}
	}
}

func (s *Service) collectRedisMaterializationBatch(first string) []string {
	batch := []string{first}
	if len(batch) >= materializeBatchSize {
		return batch
	}

	items, err := common.RedisClient.RPopCount(common.RedisContext(), materializeQueueName, materializeBatchSize-len(batch)).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		log.Printf("redis materialize batch drain error: %v", err)
		return batch
	}

	batch = append(batch, items...)
	return batch
}

func (s *Service) reserveIdempotency(key string, tx *Transaction) (*Transaction, bool, error) {
	ok, err := common.RedisSetNX(idempotencyReservationKey(key), tx.ID, idempotencyTTL)
	if err != nil {
		return nil, false, err
	}
	if ok {
		return nil, true, nil
	}

	existing, err := s.repo.GetTransactionByIdempotencyKey(key)
	if err != nil {
		return nil, false, err
	}
	return existing, false, nil
}

func (s *Service) acquireAccountLock(accountID string) (func(), error) {
	if accountID == "" {
		return nil, nil
	}

	key := fmt.Sprintf("lock:account:%s", accountID)
	deadline := time.Now().Add(2 * time.Second)
	for {
		ok, err := common.RedisSetNX(key, "1", accountLockTTL)
		if err != nil {
			return nil, err
		}
		if ok {
			return func() {
				_ = common.RedisClient.Del(common.RedisContext(), key).Err()
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, errors.New("payer account lock timeout")
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *Service) releaseIdempotencyReservation(key string) {
	_ = common.RedisClient.Del(common.RedisContext(), idempotencyReservationKey(key)).Err()
}

type fraudTracker struct {
	window time.Duration
	mu     sync.Mutex
	recent map[string][]time.Time
}

func newFraudTracker(window time.Duration) *fraudTracker {
	return &fraudTracker{
		window: window,
		recent: make(map[string][]time.Time),
	}
}

func (f *fraudTracker) ShouldFlag(accountID string, now time.Time) bool {
	f.mu.Lock()
	defer f.mu.Unlock()

	timestamps := f.recent[accountID]
	cutoff := now.Add(-f.window)
	kept := timestamps[:0]
	for _, ts := range timestamps {
		if ts.After(cutoff) {
			kept = append(kept, ts)
		}
	}

	if len(kept) >= 3 {
		f.recent[accountID] = kept
		return true
	}

	kept = append(kept, now)
	f.recent[accountID] = kept
	return false
}
