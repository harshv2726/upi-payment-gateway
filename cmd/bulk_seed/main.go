package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"time"
	"upi-gateway/internal/common"
)

func main() {
	cfg := common.LoadConfig()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}

	common.InitDB(cfg.DatabaseURL, cfg.DBMaxOpenConns, cfg.DBMaxIdleConns)
	defer common.CloseDB()

	customerCount := envIntOrDefault("SEED_CUSTOMER_COUNT", 100000)
	merchantCount := envIntOrDefault("SEED_MERCHANT_COUNT", 1000)
	batchSize := envIntOrDefault("SEED_BATCH_SIZE", 1000)
	reset := envBoolOrDefault("SEED_RESET", false)

	if reset {
		if err := resetDatabase(); err != nil {
			log.Fatal(err)
		}
	}

	start := time.Now()

	if err := seedCustomers(customerCount, batchSize); err != nil {
		log.Fatal(err)
	}
	if err := seedMerchants(merchantCount, batchSize); err != nil {
		log.Fatal(err)
	}

	log.Printf(
		"Bulk seed completed: customers=%d merchants=%d duration=%s",
		customerCount,
		merchantCount,
		time.Since(start).Round(time.Millisecond),
	)
}

func resetDatabase() error {
	queries := []string{
		`TRUNCATE webhook_deliveries, webhook_subscriptions, settlement_batches, transactions, vpas, bank_accounts, users RESTART IDENTITY CASCADE`,
	}
	for _, query := range queries {
		if _, err := common.DB.Exec(query); err != nil {
			return err
		}
	}
	return nil
}

func seedCustomers(total, batchSize int) error {
	for start := 1; start <= total; start += batchSize {
		end := min(start+batchSize-1, total)
		if err := insertUsers("customer", start, end, false); err != nil {
			return err
		}
		if err := insertAccounts("customer", start, end, false); err != nil {
			return err
		}
		if err := insertVPAs("customer", start, end, false); err != nil {
			return err
		}
		log.Printf("Seeded customers %d-%d", start, end)
	}
	return nil
}

func seedMerchants(total, batchSize int) error {
	for start := 1; start <= total; start += batchSize {
		end := min(start+batchSize-1, total)
		if err := insertUsers("merchant", start, end, true); err != nil {
			return err
		}
		if err := insertAccounts("merchant", start, end, true); err != nil {
			return err
		}
		if err := insertVPAs("merchant", start, end, true); err != nil {
			return err
		}
		log.Printf("Seeded merchants %d-%d", start, end)
	}
	return nil
}

func insertUsers(kind string, start, end int, merchant bool) error {
	args := make([]interface{}, 0, (end-start+1)*5)
	rows := make([]string, 0, end-start+1)
	now := time.Now()

	for i := start; i <= end; i++ {
		id := formatID(kind, "user", i)
		name := fmt.Sprintf("%s User %06d", title(kind), i)
		if merchant {
			name = fmt.Sprintf("Merchant %06d", i)
		}
		phone := formatPhone(kind, i)
		email := fmt.Sprintf("%s-%06d@example.com", kind, i)
		rows = append(rows, "(?, ?, ?, ?, ?)")
		args = append(args, id, name, phone, email, now)
	}

	query := "INSERT INTO users (id, name, phone, email, created_at) VALUES " + strings.Join(rows, ",") + common.InsertIgnoreClause("id")
	_, err := common.DB.Exec(common.Rebind(query), args...)
	return err
}

func insertAccounts(kind string, start, end int, merchant bool) error {
	args := make([]interface{}, 0, (end-start+1)*8)
	rows := make([]string, 0, end-start+1)
	now := time.Now()

	for i := start; i <= end; i++ {
		id := formatID(kind, "acc", i)
		userID := formatID(kind, "user", i)
		accountNumber := formatAccountNumber(kind, i)
		ifsc := "HDFC0001001"
		label := "primary"
		if merchant {
			ifsc = "SBIN0001003"
			label = "merchant"
		}
		balance := 1000000.0
		if merchant {
			balance = 500000.0
		}
		rows = append(rows, "(?, ?, ?, ?, ?, 'active', ?, ?)")
		args = append(args, id, userID, accountNumber, ifsc, label, balance, now)
	}

	query := "INSERT INTO bank_accounts (id, user_id, account_number, ifsc, label, status, balance, created_at) VALUES " + strings.Join(rows, ",") + common.InsertIgnoreClause("id")
	_, err := common.DB.Exec(common.Rebind(query), args...)
	return err
}

func insertVPAs(kind string, start, end int, merchant bool) error {
	args := make([]interface{}, 0, (end-start+1)*6)
	rows := make([]string, 0, end-start+1)
	now := time.Now()

	for i := start; i <= end; i++ {
		id := formatID(kind, "vpa", i)
		userID := formatID(kind, "user", i)
		accountID := formatID(kind, "acc", i)
		handle := fmt.Sprintf("%s%06d@upi", kind, i)
		if merchant {
			handle = fmt.Sprintf("merchant%06d@upi", i)
		}
		rows = append(rows, "(?, ?, ?, ?, 'active', ?)")
		args = append(args, id, userID, accountID, handle, now)
	}

	query := "INSERT INTO vpas (id, user_id, account_id, vpa, status, created_at) VALUES " + strings.Join(rows, ",") + common.InsertIgnoreClause("id")
	_, err := common.DB.Exec(common.Rebind(query), args...)
	return err
}

func formatID(kind, prefix string, n int) string {
	return fmt.Sprintf("%s-%s-%06d", prefix, kind, n)
}

func formatPhone(kind string, n int) string {
	base := 7000000000
	if kind == "merchant" {
		base = 8000000000
	}
	return fmt.Sprintf("%010d", base+n)
}

func formatAccountNumber(kind string, n int) string {
	prefix := "1"
	if kind == "merchant" {
		prefix = "9"
	}
	return fmt.Sprintf("%s%011d", prefix, n)
}

func envIntOrDefault(key string, fallback int) int {
	value := strings.TrimSpace(getenv(key))
	if value == "" {
		return fallback
	}
	var parsed int
	if _, err := fmt.Sscanf(value, "%d", &parsed); err != nil {
		return fallback
	}
	return parsed
}

func envBoolOrDefault(key string, fallback bool) bool {
	value := strings.TrimSpace(strings.ToLower(getenv(key)))
	if value == "" {
		return fallback
	}
	return value == "1" || value == "true" || value == "yes"
}

func getenv(key string) string {
	return os.Getenv(key)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func title(value string) string {
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}
