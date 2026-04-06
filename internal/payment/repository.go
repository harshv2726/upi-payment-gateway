package payment

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"upi-gateway/internal/common"

	"github.com/lib/pq"
)

// Repository handles database operations for payments.
type Repository struct{}

var errInsufficientFunds = errors.New("insufficient funds")
var errDuplicateIdempotency = errors.New("duplicate idempotency key")
var errQueueFull = errors.New("payment queue is full")
var errQueuedRejected = errors.New("queued transaction rejected")

const (
	ledgerStatePending   = "pending"
	ledgerStateApplied   = "applied"
	ledgerStateDiscarded = "discarded"
)

// NewRepository creates a new payment repository.
func NewRepository() *Repository {
	return &Repository{}
}

// CreateTransaction creates a new transaction record.
func (r *Repository) CreateTransaction(tx *Transaction) error {
	query := `INSERT INTO transactions (
		id, from_account_id, to_account_id, from_vpa, to_vpa, merchant_id, merchant_name,
		amount, type, status, idempotency_key, reference, fraud_flag, fraud_reason,
		settlement_status, settlement_batch_id, created_at, updated_at, settled_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	_, err := common.DB.Exec(
		common.Rebind(query),
		tx.ID,
		tx.FromAccountID,
		tx.ToAccountID,
		tx.FromVPA,
		tx.ToVPA,
		tx.MerchantID,
		tx.MerchantName,
		tx.Amount,
		tx.Type,
		tx.Status,
		tx.IdempotencyKey,
		tx.Reference,
		boolToInt(tx.FraudFlag),
		tx.FraudReason,
		tx.SettlementStatus,
		tx.SettlementBatchID,
		tx.CreatedAt,
		tx.UpdatedAt,
		tx.SettledAt,
	)
	err = mapWriteError(err)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(transactionIdempotencyCacheKey(tx.IdempotencyKey), tx, 24*time.Hour)
	}
	return err
}

// GetTransaction retrieves a transaction by ID.
func (r *Repository) GetTransaction(id string) (*Transaction, error) {
	return scanTransaction(common.DB.QueryRow(common.Rebind(transactionSelectQuery+` WHERE id = ?`), id))
}

// GetTransactionByIdempotencyKey returns the existing transaction for an idempotent request.
func (r *Repository) GetTransactionByIdempotencyKey(key string) (*Transaction, error) {
	if common.RedisEnabled() {
		var cached Transaction
		hit, err := common.RedisGetJSON(transactionIdempotencyCacheKey(key), &cached)
		if err == nil && hit {
			return &cached, nil
		}
	}

	tx, err := scanTransaction(common.DB.QueryRow(common.Rebind(transactionSelectQuery+` WHERE idempotency_key = ?`), key))
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(transactionIdempotencyCacheKey(key), tx, 24*time.Hour)
	}
	return tx, err
}

// CountRecentTransactions returns how many transfers a source account made in the recent time window.
func (r *Repository) CountRecentTransactions(accountID string, since time.Time) (int, error) {
	var count int
	query := `SELECT COUNT(*) FROM transactions WHERE from_account_id = ? AND created_at >= ?`
	err := common.DB.QueryRow(common.Rebind(query), accountID, since).Scan(&count)
	return count, err
}

// HasRecentTransactionBurst returns true when the account has already crossed the threshold.
func (r *Repository) HasRecentTransactionBurst(accountID string, since time.Time, threshold int) (bool, error) {
	if threshold <= 0 {
		return false, nil
	}

	var hit int
	query := `SELECT 1 FROM transactions WHERE from_account_id = ? AND created_at >= ? LIMIT 1 OFFSET ?`
	err := common.DB.QueryRow(common.Rebind(query), accountID, since, threshold-1).Scan(&hit)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// GetAccountByID returns basic account details needed for payment execution.
func (r *Repository) GetAccountByID(accountID string) (accountRecord, error) {
	var record accountRecord
	query := `SELECT id, user_id, balance, status FROM bank_accounts WHERE id = ?`
	err := common.DB.QueryRow(common.Rebind(query), accountID).Scan(&record.ID, &record.UserID, &record.Balance, &record.Status)
	return record, err
}

// GetAccountsByIDs fetches a set of accounts in one query.
func (r *Repository) GetAccountsByIDs(accountIDs ...string) (map[string]accountRecord, error) {
	if len(accountIDs) == 0 {
		return map[string]accountRecord{}, nil
	}

	records := make(map[string]accountRecord, len(accountIDs))
	missingIDs := make([]string, 0, len(accountIDs))
	if common.RedisEnabled() {
		for _, id := range accountIDs {
			var cached accountRecord
			hit, err := common.RedisGetJSON(paymentAccountCacheKey(id), &cached)
			if err == nil && hit {
				records[id] = cached
				continue
			}
			missingIDs = append(missingIDs, id)
		}
	} else {
		missingIDs = append(missingIDs, accountIDs...)
	}

	if len(missingIDs) == 0 {
		return records, nil
	}

	args := make([]interface{}, 0, len(missingIDs))
	placeholders := make([]string, 0, len(missingIDs))
	for _, id := range missingIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}

	query := `SELECT id, user_id, balance, status FROM bank_accounts WHERE id IN (` + strings.Join(placeholders, ", ") + `)`
	rows, err := common.DB.Query(common.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var record accountRecord
		if err := rows.Scan(&record.ID, &record.UserID, &record.Balance, &record.Status); err != nil {
			return nil, err
		}
		records[record.ID] = record
		if common.RedisEnabled() {
			_ = common.RedisSetJSON(paymentAccountCacheKey(record.ID), record, 5*time.Minute)
		}
	}

	return records, rows.Err()
}

// ResolveVPA returns the account behind a VPA.
func (r *Repository) ResolveVPA(vpa string) (vpaRecord, error) {
	var record vpaRecord
	query := `SELECT id, user_id, account_id, vpa, status FROM vpas WHERE vpa = ?`
	err := common.DB.QueryRow(common.Rebind(query), vpa).Scan(&record.ID, &record.UserID, &record.AccountID, &record.VPA, &record.Status)
	return record, err
}

// ResolveVPAs fetches a set of VPA records in one query.
func (r *Repository) ResolveVPAs(handles ...string) (map[string]vpaRecord, error) {
	if len(handles) == 0 {
		return map[string]vpaRecord{}, nil
	}

	records := make(map[string]vpaRecord, len(handles))
	missingHandles := make([]string, 0, len(handles))
	if common.RedisEnabled() {
		for _, handle := range handles {
			var cached vpaRecord
			hit, err := common.RedisGetJSON(paymentVPACacheKey(handle), &cached)
			if err == nil && hit {
				records[handle] = cached
				continue
			}
			missingHandles = append(missingHandles, handle)
		}
	} else {
		missingHandles = append(missingHandles, handles...)
	}

	if len(missingHandles) == 0 {
		return records, nil
	}

	args := make([]interface{}, 0, len(missingHandles))
	placeholders := make([]string, 0, len(missingHandles))
	for _, handle := range missingHandles {
		placeholders = append(placeholders, "?")
		args = append(args, handle)
	}

	query := `SELECT id, user_id, account_id, vpa, status FROM vpas WHERE vpa IN (` + strings.Join(placeholders, ", ") + `)`
	rows, err := common.DB.Query(common.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var record vpaRecord
		if err := rows.Scan(&record.ID, &record.UserID, &record.AccountID, &record.VPA, &record.Status); err != nil {
			return nil, err
		}
		records[record.VPA] = record
		if common.RedisEnabled() {
			_ = common.RedisSetJSON(paymentVPACacheKey(record.VPA), record, 5*time.Minute)
		}
	}

	return records, rows.Err()
}

// AppendLedgerEntries validates the accounts and records append-only debit/credit entries.
func (r *Repository) AppendLedgerEntries(record *Transaction) error {
	tx, err := common.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	accounts, err := loadAccountsTx(tx, record.FromAccountID, record.ToAccountID)
	if err != nil {
		return err
	}

	fromAccount, ok := accounts[record.FromAccountID]
	if !ok || fromAccount.Status != "active" {
		return r.failQueuedTransactionTx(tx, record, "payer account inactive", settlementStatusOnFailure(record))
	}
	toAccount, ok := accounts[record.ToAccountID]
	if !ok || toAccount.Status != "active" {
		return r.failQueuedTransactionTx(tx, record, "beneficiary account inactive", settlementStatusOnFailure(record))
	}
	if fromAccount.Balance < record.Amount {
		return r.failQueuedTransactionTx(tx, record, "insufficient balance", settlementStatusOnFailure(record))
	}

	if _, err := tx.Exec(
		common.Rebind(`UPDATE transactions SET status = ?, updated_at = ? WHERE id = ? AND status = ?`),
		statusProcessing,
		time.Now(),
		record.ID,
		statusPending,
	); err != nil {
		return err
	}

	insertLedgerQuery := common.Rebind(`INSERT INTO ledger_entries (
		id, transaction_id, account_id, direction, amount, state, materialized_at, created_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?)` + common.InsertIgnoreClause("id"))

	now := time.Now()
	if _, err := tx.Exec(insertLedgerQuery, ledgerEntryID(record.ID, "debit"), record.ID, record.FromAccountID, "debit", record.Amount, ledgerStatePending, nil, now); err != nil {
		return err
	}
	if _, err := tx.Exec(insertLedgerQuery, ledgerEntryID(record.ID, "credit"), record.ID, record.ToAccountID, "credit", record.Amount, ledgerStatePending, nil, now); err != nil {
		return err
	}

	return tx.Commit()
}

// MaterializeTransaction applies queued ledger entries into account balances.
func (r *Repository) MaterializeTransaction(transactionID string) error {
	return r.MaterializeTransactions([]string{transactionID})
}

// MaterializeTransactions applies queued ledger entries into account balances in batch order.
func (r *Repository) MaterializeTransactions(transactionIDs []string) error {
	transactionIDs = uniqueStringsInOrder(transactionIDs)
	if len(transactionIDs) == 0 {
		return nil
	}

	tx, err := common.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	records, err := loadTransactionsTx(tx, transactionIDs)
	if err != nil {
		return err
	}

	pendingEntries, err := loadPendingLedgerCountsTx(tx, transactionIDs)
	if err != nil {
		return err
	}

	pendingIDs := make([]string, 0, len(transactionIDs))
	accountIDs := make([]string, 0, len(transactionIDs)*2)
	seenAccounts := make(map[string]struct{}, len(transactionIDs)*2)
	for _, transactionID := range transactionIDs {
		if pendingEntries[transactionID] == 0 {
			continue
		}
		record, ok := records[transactionID]
		if !ok {
			continue
		}
		pendingIDs = append(pendingIDs, transactionID)
		if _, ok := seenAccounts[record.FromAccountID]; !ok {
			accountIDs = append(accountIDs, record.FromAccountID)
			seenAccounts[record.FromAccountID] = struct{}{}
		}
		if _, ok := seenAccounts[record.ToAccountID]; !ok {
			accountIDs = append(accountIDs, record.ToAccountID)
			seenAccounts[record.ToAccountID] = struct{}{}
		}
	}
	if len(pendingIDs) == 0 {
		return tx.Commit()
	}

	accounts, err := loadAccountsTx(tx, accountIDs...)
	if err != nil {
		return err
	}

	now := time.Now()
	successIDs := make([]string, 0, len(pendingIDs))
	failed := make(map[string]materializationFailure, len(pendingIDs))
	changedBalances := make(map[string]float64, len(accountIDs))
	changedAccountIDs := make([]string, 0, len(accountIDs))

	for _, transactionID := range pendingIDs {
		record := records[transactionID]
		fromAccount, ok := accounts[record.FromAccountID]
		if !ok || fromAccount.Status != "active" {
			failed[transactionID] = materializationFailure{
				Reason:           "payer account inactive",
				SettlementStatus: settlementStatusOnFailure(record),
			}
			continue
		}

		toAccount, ok := accounts[record.ToAccountID]
		if !ok || toAccount.Status != "active" {
			failed[transactionID] = materializationFailure{
				Reason:           "beneficiary account inactive",
				SettlementStatus: settlementStatusOnFailure(record),
			}
			continue
		}

		if fromAccount.Balance < record.Amount {
			failed[transactionID] = materializationFailure{
				Reason:           "insufficient balance",
				SettlementStatus: settlementStatusOnFailure(record),
			}
			continue
		}

		fromAccount.Balance -= record.Amount
		toAccount.Balance += record.Amount
		accounts[record.FromAccountID] = fromAccount
		accounts[record.ToAccountID] = toAccount

		if _, seen := changedBalances[record.FromAccountID]; !seen {
			changedAccountIDs = append(changedAccountIDs, record.FromAccountID)
		}
		changedBalances[record.FromAccountID] = fromAccount.Balance
		if _, seen := changedBalances[record.ToAccountID]; !seen {
			changedAccountIDs = append(changedAccountIDs, record.ToAccountID)
		}
		changedBalances[record.ToAccountID] = toAccount.Balance
		successIDs = append(successIDs, transactionID)
	}

	if len(changedAccountIDs) > 0 {
		if err := updateAccountBalancesTx(tx, changedAccountIDs, changedBalances); err != nil {
			return err
		}
	}

	failedIDs := make([]string, 0, len(failed))
	for _, transactionID := range pendingIDs {
		if _, ok := failed[transactionID]; ok {
			failedIDs = append(failedIDs, transactionID)
		}
	}

	if len(successIDs) > 0 {
		if err := updateLedgerStateTx(tx, successIDs, ledgerStateApplied, now); err != nil {
			return err
		}
		if err := markTransactionsSuccessTx(tx, successIDs, now); err != nil {
			return err
		}
	}

	if len(failedIDs) > 0 {
		if err := updateLedgerStateTx(tx, failedIDs, ledgerStateDiscarded, now); err != nil {
			return err
		}
		if err := markTransactionsFailedTx(tx, failedIDs, failed, now); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return err
	}

	if len(changedAccountIDs) > 0 {
		invalidatePaymentAccountCache(changedAccountIDs...)
	}
	return nil
}

// MarkTransactionProcessing marks a queued transaction as picked up.
func (r *Repository) MarkTransactionProcessing(id string) error {
	_, err := common.DB.Exec(common.Rebind(`UPDATE transactions SET status = ?, updated_at = ? WHERE id = ? AND status = ?`), statusProcessing, time.Now(), id, statusPending)
	return err
}

// TransferBalance atomically moves funds between accounts.
func (r *Repository) TransferBalance(fromAccountID, toAccountID string, amount float64) error {
	tx, err := common.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var fromBalance float64
	if err := tx.QueryRow(common.Rebind(`SELECT balance FROM bank_accounts WHERE id = ?`), fromAccountID).Scan(&fromBalance); err != nil {
		return err
	}
	if fromBalance < amount {
		return sql.ErrNoRows
	}

	if _, err := tx.Exec(common.Rebind(`UPDATE bank_accounts SET balance = balance - ? WHERE id = ?`), amount, fromAccountID); err != nil {
		return err
	}
	if _, err := tx.Exec(common.Rebind(`UPDATE bank_accounts SET balance = balance + ? WHERE id = ?`), amount, toAccountID); err != nil {
		return err
	}

	return tx.Commit()
}

// ExecuteTransferAndRecord atomically debits, credits, and records a transaction.
func (r *Repository) ExecuteTransferAndRecord(record *Transaction) error {
	tx, err := common.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	insertQuery := common.Rebind(`INSERT INTO transactions (
		id, from_account_id, to_account_id, from_vpa, to_vpa, merchant_id, merchant_name,
		amount, type, status, idempotency_key, reference, fraud_flag, fraud_reason,
		settlement_status, settlement_batch_id, created_at, updated_at, settled_at
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)

	if _, err := tx.Exec(
		insertQuery,
		record.ID,
		record.FromAccountID,
		record.ToAccountID,
		record.FromVPA,
		record.ToVPA,
		record.MerchantID,
		record.MerchantName,
		record.Amount,
		record.Type,
		record.Status,
		record.IdempotencyKey,
		record.Reference,
		boolToInt(record.FraudFlag),
		record.FraudReason,
		record.SettlementStatus,
		record.SettlementBatchID,
		record.CreatedAt,
		record.UpdatedAt,
		record.SettledAt,
	); err != nil {
		return mapWriteError(err)
	}

	debitQuery := common.Rebind(`UPDATE bank_accounts SET balance = balance - ? WHERE id = ? AND status = 'active' AND balance >= ?`)
	result, err := tx.Exec(debitQuery, record.Amount, record.FromAccountID, record.Amount)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		settlementStatus := record.SettlementStatus
		if record.Type == transactionTypeP2M {
			settlementStatus = "cancelled"
		}
		updateFailure := common.Rebind(`UPDATE transactions SET status = 'failed', fraud_reason = 'insufficient balance', settlement_status = ?, updated_at = ? WHERE id = ?`)
		if _, updateErr := tx.Exec(updateFailure, settlementStatus, time.Now(), record.ID); updateErr != nil {
			return updateErr
		}
		record.Status = statusFailed
		record.FraudReason = "insufficient balance"
		record.SettlementStatus = settlementStatus
		return tx.Commit()
	}

	creditQuery := common.Rebind(`UPDATE bank_accounts SET balance = balance + ? WHERE id = ? AND status = 'active'`)
	result, err = tx.Exec(creditQuery, record.Amount, record.ToAccountID)
	if err != nil {
		return err
	}

	rowsAffected, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return sql.ErrNoRows
	}

	return tx.Commit()
}

// CompleteQueuedTransaction applies the stored transfer and marks the transaction terminal.
func (r *Repository) CompleteQueuedTransaction(record *Transaction) error {
	tx, err := common.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	debitQuery := common.Rebind(`UPDATE bank_accounts SET balance = balance - ? WHERE id = ? AND status = 'active' AND balance >= ?`)
	result, err := tx.Exec(debitQuery, record.Amount, record.FromAccountID, record.Amount)
	if err != nil {
		return err
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		failQuery := common.Rebind(`UPDATE transactions SET status = 'failed', fraud_reason = 'insufficient balance', settlement_status = ?, updated_at = ? WHERE id = ?`)
		settlementStatus := record.SettlementStatus
		if record.Type == transactionTypeP2M {
			settlementStatus = "cancelled"
		}
		if _, err := tx.Exec(failQuery, settlementStatus, time.Now(), record.ID); err != nil {
			return err
		}
		return tx.Commit()
	}

	creditQuery := common.Rebind(`UPDATE bank_accounts SET balance = balance + ? WHERE id = ? AND status = 'active'`)
	result, err = tx.Exec(creditQuery, record.Amount, record.ToAccountID)
	if err != nil {
		return err
	}

	rowsAffected, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		failQuery := common.Rebind(`UPDATE transactions SET status = 'failed', fraud_reason = 'beneficiary account inactive', settlement_status = ?, updated_at = ? WHERE id = ?`)
		settlementStatus := record.SettlementStatus
		if record.Type == transactionTypeP2M {
			settlementStatus = "cancelled"
		}
		if _, err := tx.Exec(failQuery, settlementStatus, time.Now(), record.ID); err != nil {
			return err
		}
		return tx.Commit()
	}

	successQuery := common.Rebind(`UPDATE transactions SET status = 'success', updated_at = ? WHERE id = ?`)
	if _, err := tx.Exec(successQuery, time.Now(), record.ID); err != nil {
		return err
	}

	return tx.Commit()
}

// MarkTransactionFailed updates a queued transaction when it cannot be scheduled.
func (r *Repository) MarkTransactionFailed(id, reason, settlementStatus string) error {
	query := common.Rebind(`UPDATE transactions SET status = 'failed', fraud_reason = ?, settlement_status = ?, updated_at = ? WHERE id = ?`)
	_, err := common.DB.Exec(query, reason, settlementStatus, time.Now(), id)
	return err
}

// MarkLedgerDiscarded marks pending ledger entries as not to be materialized.
func (r *Repository) MarkLedgerDiscarded(transactionID string) error {
	_, err := common.DB.Exec(
		common.Rebind(`UPDATE ledger_entries SET state = ?, materialized_at = ? WHERE transaction_id = ? AND state = ?`),
		ledgerStateDiscarded,
		time.Now(),
		transactionID,
		ledgerStatePending,
	)
	return err
}

func mapWriteError(err error) error {
	if err == nil {
		return nil
	}

	var pqErr *pq.Error
	if errors.As(err, &pqErr) && pqErr.Code == "23505" {
		return errDuplicateIdempotency
	}

	if strings.Contains(err.Error(), "UNIQUE constraint failed: transactions.idempotency_key") {
		return errDuplicateIdempotency
	}

	return err
}

func settlementStatusOnFailure(record *Transaction) string {
	if record.Type == transactionTypeP2M {
		return "cancelled"
	}
	return record.SettlementStatus
}

func (r *Repository) failQueuedTransactionTx(tx *sql.Tx, record *Transaction, reason, settlementStatus string) error {
	if _, err := tx.Exec(
		common.Rebind(`UPDATE transactions SET status = 'failed', fraud_reason = ?, settlement_status = ?, updated_at = ? WHERE id = ?`),
		reason,
		settlementStatus,
		time.Now(),
		record.ID,
	); err != nil {
		return err
	}

	record.Status = statusFailed
	record.FraudReason = reason
	record.SettlementStatus = settlementStatus
	if err := tx.Commit(); err != nil {
		return err
	}
	return fmt.Errorf("%w: %s", errQueuedRejected, reason)
}

func (r *Repository) discardLedgerEntriesTx(tx *sql.Tx, transactionID string) error {
	_, err := tx.Exec(
		common.Rebind(`UPDATE ledger_entries SET state = ?, materialized_at = ? WHERE transaction_id = ? AND state = ?`),
		ledgerStateDiscarded,
		time.Now(),
		transactionID,
		ledgerStatePending,
	)
	return err
}

type materializationFailure struct {
	Reason           string
	SettlementStatus string
}

func loadTransactionsTx(tx *sql.Tx, transactionIDs []string) (map[string]*Transaction, error) {
	args := make([]interface{}, 0, len(transactionIDs))
	placeholders := make([]string, 0, len(transactionIDs))
	for _, id := range transactionIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}

	query := common.Rebind(transactionSelectQuery + ` WHERE id IN (` + strings.Join(placeholders, ", ") + `)`)
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	records := make(map[string]*Transaction, len(transactionIDs))
	for rows.Next() {
		record, err := scanTransactionRows(rows)
		if err != nil {
			return nil, err
		}
		records[record.ID] = record
	}
	return records, rows.Err()
}

func loadPendingLedgerCountsTx(tx *sql.Tx, transactionIDs []string) (map[string]int, error) {
	args := make([]interface{}, 0, len(transactionIDs)+1)
	placeholders := make([]string, 0, len(transactionIDs))
	for _, id := range transactionIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	args = append(args, ledgerStatePending)

	query := common.Rebind(`SELECT transaction_id, COUNT(*) FROM ledger_entries WHERE transaction_id IN (` + strings.Join(placeholders, ", ") + `) AND state = ? GROUP BY transaction_id`)
	rows, err := tx.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	counts := make(map[string]int, len(transactionIDs))
	for rows.Next() {
		var transactionID string
		var count int
		if err := rows.Scan(&transactionID, &count); err != nil {
			return nil, err
		}
		counts[transactionID] = count
	}
	return counts, rows.Err()
}

func updateAccountBalancesTx(tx *sql.Tx, accountIDs []string, balances map[string]float64) error {
	if len(accountIDs) == 0 {
		return nil
	}

	var builder strings.Builder
	args := make([]interface{}, 0, len(accountIDs)*3)
	builder.WriteString(`UPDATE bank_accounts SET balance = CASE`)
	for _, accountID := range accountIDs {
		builder.WriteString(` WHEN id = ? THEN CAST(? AS DOUBLE PRECISION)`)
		args = append(args, accountID, balances[accountID])
	}
	builder.WriteString(` END WHERE id IN (`)
	for i, accountID := range accountIDs {
		if i > 0 {
			builder.WriteString(`, `)
		}
		builder.WriteString(`?`)
		args = append(args, accountID)
	}
	builder.WriteString(`)`)

	_, err := tx.Exec(common.Rebind(builder.String()), args...)
	return err
}

func updateLedgerStateTx(tx *sql.Tx, transactionIDs []string, state string, materializedAt time.Time) error {
	if len(transactionIDs) == 0 {
		return nil
	}

	args := make([]interface{}, 0, len(transactionIDs)+3)
	placeholders := make([]string, 0, len(transactionIDs))
	args = append(args, state, materializedAt)
	for _, id := range transactionIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	args = append(args, ledgerStatePending)

	query := `UPDATE ledger_entries SET state = ?, materialized_at = ? WHERE transaction_id IN (` + strings.Join(placeholders, ", ") + `) AND state = ?`
	_, err := tx.Exec(common.Rebind(query), args...)
	return err
}

func markTransactionsSuccessTx(tx *sql.Tx, transactionIDs []string, updatedAt time.Time) error {
	if len(transactionIDs) == 0 {
		return nil
	}

	args := make([]interface{}, 0, len(transactionIDs)+2)
	placeholders := make([]string, 0, len(transactionIDs))
	args = append(args, updatedAt)
	for _, id := range transactionIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}

	query := `UPDATE transactions SET status = 'success', fraud_reason = '', updated_at = ? WHERE id IN (` + strings.Join(placeholders, ", ") + `)`
	_, err := tx.Exec(common.Rebind(query), args...)
	return err
}

func markTransactionsFailedTx(tx *sql.Tx, transactionIDs []string, failures map[string]materializationFailure, updatedAt time.Time) error {
	if len(transactionIDs) == 0 {
		return nil
	}

	args := make([]interface{}, 0, len(transactionIDs)*5+1)
	var builder strings.Builder
	builder.WriteString(`UPDATE transactions SET status = 'failed', fraud_reason = CASE id`)
	for _, id := range transactionIDs {
		builder.WriteString(` WHEN ? THEN ?`)
		args = append(args, id, failures[id].Reason)
	}
	builder.WriteString(` END, settlement_status = CASE id`)
	for _, id := range transactionIDs {
		builder.WriteString(` WHEN ? THEN ?`)
		args = append(args, id, failures[id].SettlementStatus)
	}
	builder.WriteString(` END, updated_at = ? WHERE id IN (`)
	args = append(args, updatedAt)
	for i, id := range transactionIDs {
		if i > 0 {
			builder.WriteString(`, `)
		}
		builder.WriteString(`?`)
		args = append(args, id)
	}
	builder.WriteString(`)`)

	_, err := tx.Exec(common.Rebind(builder.String()), args...)
	return err
}

func loadAccountsTx(tx *sql.Tx, accountIDs ...string) (map[string]accountRecord, error) {
	args := make([]interface{}, 0, len(accountIDs))
	placeholders := make([]string, 0, len(accountIDs))
	for _, id := range accountIDs {
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}

	query := `SELECT id, user_id, balance, status FROM bank_accounts WHERE id IN (` + strings.Join(placeholders, ", ") + `)`
	rows, err := tx.Query(common.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	records := make(map[string]accountRecord, len(accountIDs))
	for rows.Next() {
		var record accountRecord
		if err := rows.Scan(&record.ID, &record.UserID, &record.Balance, &record.Status); err != nil {
			return nil, err
		}
		records[record.ID] = record
	}
	return records, rows.Err()
}

func ledgerEntryID(transactionID, direction string) string {
	return fmt.Sprintf("%s:%s", transactionID, direction)
}

func uniqueStringsInOrder(items []string) []string {
	if len(items) == 0 {
		return nil
	}

	seen := make(map[string]struct{}, len(items))
	result := make([]string, 0, len(items))
	for _, item := range items {
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}

func paymentAccountCacheKey(id string) string {
	return fmt.Sprintf("payment:account:%s", id)
}

func paymentVPACacheKey(handle string) string {
	return fmt.Sprintf("payment:vpa:%s", handle)
}

func transactionIdempotencyCacheKey(key string) string {
	return fmt.Sprintf("payment:idem:%s", key)
}

func idempotencyReservationKey(key string) string {
	return fmt.Sprintf("payment:idem:lock:%s", key)
}

func invalidatePaymentAccountCache(accountIDs ...string) {
	if !common.RedisEnabled() || len(accountIDs) == 0 {
		return
	}

	keys := make([]string, 0, len(accountIDs))
	for _, id := range accountIDs {
		keys = append(keys, paymentAccountCacheKey(id))
	}
	_ = common.RedisClient.Del(common.RedisContext(), keys...).Err()
}

// CreateWebhookSubscription stores a simulated webhook endpoint.
func (r *Repository) CreateWebhookSubscription(subscription *WebhookSubscription) error {
	query := `INSERT INTO webhook_subscriptions (id, url, event_type, created_at) VALUES (?, ?, ?, ?)`
	_, err := common.DB.Exec(common.Rebind(query), subscription.ID, subscription.URL, subscription.EventType, subscription.CreatedAt)
	return err
}

// ListWebhookSubscriptions returns all registered webhook subscriptions.
func (r *Repository) ListWebhookSubscriptions() ([]WebhookSubscription, error) {
	rows, err := common.DB.Query(`SELECT id, url, event_type, created_at FROM webhook_subscriptions ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WebhookSubscription, 0)
	for rows.Next() {
		var item WebhookSubscription
		if err := rows.Scan(&item.ID, &item.URL, &item.EventType, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

// CreateWebhookDelivery records a simulated webhook delivery.
func (r *Repository) CreateWebhookDelivery(delivery *WebhookDelivery) error {
	query := `INSERT INTO webhook_deliveries (id, subscription_id, transaction_id, event_type, payload, status, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`
	_, err := common.DB.Exec(common.Rebind(query), delivery.ID, delivery.SubscriptionID, delivery.TransactionID, delivery.EventType, delivery.Payload, delivery.Status, delivery.CreatedAt)
	return err
}

// ListWebhookDeliveries returns recorded webhook deliveries, optionally filtered by transaction.
func (r *Repository) ListWebhookDeliveries(transactionID string) ([]WebhookDelivery, error) {
	query := `SELECT id, subscription_id, transaction_id, event_type, payload, status, created_at FROM webhook_deliveries`
	args := []interface{}{}
	if transactionID != "" {
		query += ` WHERE transaction_id = ?`
		args = append(args, transactionID)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := common.DB.Query(common.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]WebhookDelivery, 0)
	for rows.Next() {
		var item WebhookDelivery
		if err := rows.Scan(&item.ID, &item.SubscriptionID, &item.TransactionID, &item.EventType, &item.Payload, &item.Status, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}

	return items, rows.Err()
}

// ListPendingSettlementTransactions fetches successful merchant transactions that have not been settled.
func (r *Repository) ListPendingSettlementTransactions() ([]Transaction, error) {
	rows, err := common.DB.Query(common.Rebind(transactionSelectQuery + ` WHERE type = 'P2M' AND status = 'success' AND settlement_status = 'pending' ORDER BY created_at ASC`))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]Transaction, 0)
	for rows.Next() {
		item, err := scanTransactionRows(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *item)
	}

	return items, rows.Err()
}

// CreateSettlementBatch saves a settlement batch summary.
func (r *Repository) CreateSettlementBatch(batch *SettlementBatch) error {
	query := `INSERT INTO settlement_batches (id, batch_reference, transaction_count, total_amount, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`
	_, err := common.DB.Exec(common.Rebind(query), batch.ID, batch.BatchReference, batch.TransactionCount, batch.TotalAmount, batch.Status, batch.CreatedAt)
	return err
}

// MarkTransactionsSettled updates transactions after a batch is processed.
func (r *Repository) MarkTransactionsSettled(batchID string, transactionIDs []string, settledAt time.Time) error {
	tx, err := common.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, id := range transactionIDs {
		if _, err := tx.Exec(
			common.Rebind(`UPDATE transactions SET settlement_status = 'settled', settlement_batch_id = ?, settled_at = ?, updated_at = ? WHERE id = ?`),
			batchID,
			settledAt,
			settledAt,
			id,
		); err != nil {
			return err
		}
	}

	return tx.Commit()
}

// ListSettlementBatches returns created settlement batches.
func (r *Repository) ListSettlementBatches() ([]SettlementBatch, error) {
	rows, err := common.DB.Query(`SELECT id, batch_reference, transaction_count, total_amount, status, created_at FROM settlement_batches ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]SettlementBatch, 0)
	for rows.Next() {
		var batch SettlementBatch
		if err := rows.Scan(&batch.ID, &batch.BatchReference, &batch.TransactionCount, &batch.TotalAmount, &batch.Status, &batch.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, batch)
	}

	return items, rows.Err()
}

const transactionSelectQuery = `SELECT id, from_account_id, to_account_id, from_vpa, to_vpa, merchant_id, merchant_name, amount, type, status, idempotency_key, reference, fraud_flag, fraud_reason, settlement_status, settlement_batch_id, created_at, updated_at, settled_at FROM transactions`

type accountRecord struct {
	ID      string
	UserID  string
	Balance float64
	Status  string
}

type vpaRecord struct {
	ID        string
	UserID    string
	AccountID string
	VPA       string
	Status    string
}

func scanTransaction(row rowScanner) (*Transaction, error) {
	var tx Transaction
	var fraudFlag int
	var settledAt sql.NullTime
	err := row.Scan(
		&tx.ID,
		&tx.FromAccountID,
		&tx.ToAccountID,
		&tx.FromVPA,
		&tx.ToVPA,
		&tx.MerchantID,
		&tx.MerchantName,
		&tx.Amount,
		&tx.Type,
		&tx.Status,
		&tx.IdempotencyKey,
		&tx.Reference,
		&fraudFlag,
		&tx.FraudReason,
		&tx.SettlementStatus,
		&tx.SettlementBatchID,
		&tx.CreatedAt,
		&tx.UpdatedAt,
		&settledAt,
	)
	if err != nil {
		return nil, err
	}
	tx.FraudFlag = fraudFlag == 1
	if settledAt.Valid {
		tx.SettledAt = &settledAt.Time
	}
	return &tx, nil
}

func scanTransactionRows(rows *sql.Rows) (*Transaction, error) {
	return scanTransaction(rows)
}

type rowScanner interface {
	Scan(dest ...interface{}) error
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
