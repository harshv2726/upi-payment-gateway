package account

import (
	"database/sql"
	"fmt"
	"time"
	"upi-gateway/internal/common"
)

// Repository handles database operations for accounts
type Repository struct{}

// NewRepository creates a new account repository
func NewRepository() *Repository {
	return &Repository{}
}

// CreateBankAccount creates a new bank account
func (r *Repository) CreateBankAccount(acc *BankAccount) error {
	query := common.Rebind(`INSERT INTO bank_accounts (id, user_id, account_number, ifsc, label, status, balance, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	_, err := common.DB.Exec(query, acc.ID, acc.UserID, acc.AccountNumber, acc.IFSC, acc.Label, acc.Status, acc.Balance, acc.CreatedAt)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(accountCacheKey(acc.ID), acc, 5*time.Minute)
	}
	return err
}

// GetBankAccount retrieves a bank account by ID
func (r *Repository) GetBankAccount(id string) (*BankAccount, error) {
	if common.RedisEnabled() {
		var cached BankAccount
		hit, err := common.RedisGetJSON(accountCacheKey(id), &cached)
		if err == nil && hit {
			return &cached, nil
		}
	}

	var acc BankAccount
	query := common.Rebind(`SELECT id, user_id, account_number, ifsc, label, status, balance, created_at FROM bank_accounts WHERE id = ?`)
	err := common.DB.QueryRow(query, id).Scan(&acc.ID, &acc.UserID, &acc.AccountNumber, &acc.IFSC, &acc.Label, &acc.Status, &acc.Balance, &acc.CreatedAt)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(accountCacheKey(acc.ID), &acc, 5*time.Minute)
	}
	return &acc, err
}

// ListBankAccounts returns all accounts or filters by user.
func (r *Repository) ListBankAccounts(userID string) ([]BankAccount, error) {
	query := `SELECT id, user_id, account_number, ifsc, label, status, balance, created_at FROM bank_accounts`
	args := []interface{}{}
	if userID != "" {
		query += ` WHERE user_id = ?`
		args = append(args, userID)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := common.DB.Query(common.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	accounts := make([]BankAccount, 0)
	for rows.Next() {
		var acc BankAccount
		if err := rows.Scan(&acc.ID, &acc.UserID, &acc.AccountNumber, &acc.IFSC, &acc.Label, &acc.Status, &acc.Balance, &acc.CreatedAt); err != nil {
			return nil, err
		}
		accounts = append(accounts, acc)
	}

	return accounts, rows.Err()
}

// CreateVPA creates a new VPA
func (r *Repository) CreateVPA(vpa *VPA) error {
	query := common.Rebind(`INSERT INTO vpas (id, user_id, account_id, vpa, status, created_at) VALUES (?, ?, ?, ?, ?, ?)`)
	_, err := common.DB.Exec(query, vpa.ID, vpa.UserID, vpa.AccountID, vpa.VPA, vpa.Status, vpa.CreatedAt)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(vpaIDCacheKey(vpa.ID), vpa, 5*time.Minute)
		_ = common.RedisSetJSON(vpaHandleCacheKey(vpa.VPA), vpa, 5*time.Minute)
	}
	return err
}

// GetVPA retrieves a VPA by ID
func (r *Repository) GetVPA(id string) (*VPA, error) {
	if common.RedisEnabled() {
		var cached VPA
		hit, err := common.RedisGetJSON(vpaIDCacheKey(id), &cached)
		if err == nil && hit {
			return &cached, nil
		}
	}

	var v VPA
	query := common.Rebind(`SELECT id, user_id, account_id, vpa, status, created_at FROM vpas WHERE id = ?`)
	err := common.DB.QueryRow(query, id).Scan(&v.ID, &v.UserID, &v.AccountID, &v.VPA, &v.Status, &v.CreatedAt)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(vpaIDCacheKey(v.ID), &v, 5*time.Minute)
		_ = common.RedisSetJSON(vpaHandleCacheKey(v.VPA), &v, 5*time.Minute)
	}
	return &v, err
}

// GetVPAByHandle resolves a VPA string.
func (r *Repository) GetVPAByHandle(handle string) (*VPA, error) {
	if common.RedisEnabled() {
		var cached VPA
		hit, err := common.RedisGetJSON(vpaHandleCacheKey(handle), &cached)
		if err == nil && hit {
			return &cached, nil
		}
	}

	var v VPA
	query := common.Rebind(`SELECT id, user_id, account_id, vpa, status, created_at FROM vpas WHERE vpa = ?`)
	err := common.DB.QueryRow(query, handle).Scan(&v.ID, &v.UserID, &v.AccountID, &v.VPA, &v.Status, &v.CreatedAt)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(vpaIDCacheKey(v.ID), &v, 5*time.Minute)
		_ = common.RedisSetJSON(vpaHandleCacheKey(v.VPA), &v, 5*time.Minute)
	}
	return &v, err
}

// ListVPAs returns all VPAs or filters by user/account.
func (r *Repository) ListVPAs(userID, accountID string) ([]VPA, error) {
	query := `SELECT id, user_id, account_id, vpa, status, created_at FROM vpas WHERE 1=1`
	args := make([]interface{}, 0, 2)
	if userID != "" {
		query += ` AND user_id = ?`
		args = append(args, userID)
	}
	if accountID != "" {
		query += ` AND account_id = ?`
		args = append(args, accountID)
	}
	query += ` ORDER BY created_at DESC`

	rows, err := common.DB.Query(common.Rebind(query), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	vpas := make([]VPA, 0)
	for rows.Next() {
		var v VPA
		if err := rows.Scan(&v.ID, &v.UserID, &v.AccountID, &v.VPA, &v.Status, &v.CreatedAt); err != nil {
			return nil, err
		}
		vpas = append(vpas, v)
	}

	return vpas, rows.Err()
}

// UpdateAccountBalance applies an additive balance change.
func (r *Repository) UpdateAccountBalance(accountID string, delta float64) (*BankAccount, error) {
	query := common.Rebind(`UPDATE bank_accounts SET balance = balance + ? WHERE id = ?`)
	result, err := common.DB.Exec(query, delta, accountID)
	if err != nil {
		return nil, err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return nil, err
	}
	if rowsAffected == 0 {
		return nil, sql.ErrNoRows
	}

	account, err := r.GetBankAccount(accountID)
	if err == nil && common.RedisEnabled() {
		_ = common.RedisSetJSON(accountCacheKey(accountID), account, 5*time.Minute)
	}
	return account, err
}

func accountCacheKey(id string) string {
	return fmt.Sprintf("account:%s", id)
}

func vpaIDCacheKey(id string) string {
	return fmt.Sprintf("vpa:id:%s", id)
}

func vpaHandleCacheKey(handle string) string {
	return fmt.Sprintf("vpa:handle:%s", handle)
}
