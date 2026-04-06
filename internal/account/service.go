package account

import (
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Service handles account business logic
type Service struct {
	repo *Repository
}

// NewService creates a new account service
func NewService(repo *Repository) *Service {
	return &Service{repo: repo}
}

// CreateBankAccount creates a new bank account
func (s *Service) CreateBankAccount(req CreateAccountRequest) (*BankAccount, error) {
	if req.UserID == "" || req.AccountNumber == "" || req.IFSC == "" {
		return nil, errors.New("missing required fields")
	}
	if req.Balance < 0 {
		return nil, errors.New("opening balance cannot be negative")
	}

	label := strings.TrimSpace(req.Label)
	if label == "" {
		label = "primary"
	}

	acc := &BankAccount{
		ID:            uuid.New().String(),
		UserID:        req.UserID,
		AccountNumber: req.AccountNumber, // TODO: Encrypt
		IFSC:          req.IFSC,
		Label:         label,
		Status:        "active",
		Balance:       req.Balance,
		CreatedAt:     time.Now(),
	}

	err := s.repo.CreateBankAccount(acc)
	if err != nil {
		return nil, err
	}

	return acc, nil
}

// GetBankAccount retrieves an account
func (s *Service) GetBankAccount(id string) (*BankAccount, error) {
	return s.repo.GetBankAccount(id)
}

// ListBankAccounts returns bank accounts for the given user or all accounts.
func (s *Service) ListBankAccounts(userID string) ([]BankAccount, error) {
	return s.repo.ListBankAccounts(userID)
}

// CreateVPA creates a new VPA
func (s *Service) CreateVPA(req CreateVPARequest) (*VPA, error) {
	if req.UserID == "" || req.AccountID == "" || req.VPA == "" {
		return nil, errors.New("missing required fields")
	}

	if _, err := s.repo.GetBankAccount(req.AccountID); err != nil {
		return nil, errors.New("linked bank account not found")
	}

	vpa := &VPA{
		ID:        uuid.New().String(),
		UserID:    req.UserID,
		AccountID: req.AccountID,
		VPA:       req.VPA,
		Status:    "active",
		CreatedAt: time.Now(),
	}

	err := s.repo.CreateVPA(vpa)
	if err != nil {
		return nil, err
	}

	return vpa, nil
}

// GetVPA retrieves a VPA
func (s *Service) GetVPA(id string) (*VPA, error) {
	return s.repo.GetVPA(id)
}

// ResolveVPA returns a VPA by handle.
func (s *Service) ResolveVPA(handle string) (*VPA, error) {
	return s.repo.GetVPAByHandle(handle)
}

// ListVPAs returns VPAs for the given filters.
func (s *Service) ListVPAs(userID, accountID string) ([]VPA, error) {
	return s.repo.ListVPAs(userID, accountID)
}

// AdjustBalance lets the simulator top up or debit accounts directly.
func (s *Service) AdjustBalance(req AdjustBalanceRequest) (*BankAccount, error) {
	if req.AccountID == "" {
		return nil, errors.New("missing account_id")
	}
	if req.Amount == 0 {
		return nil, errors.New("amount cannot be zero")
	}

	account, err := s.repo.GetBankAccount(req.AccountID)
	if err != nil {
		return nil, err
	}
	if account.Balance+req.Amount < 0 {
		return nil, errors.New("insufficient funds for adjustment")
	}

	return s.repo.UpdateAccountBalance(req.AccountID, req.Amount)
}
