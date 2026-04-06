package common

import (
	"database/sql"
	"log"
	"strings"

	_ "github.com/lib/pq"
)

var DB *sql.DB

// InitDB initializes the PostgreSQL connection.
func InitDB(dataSourceName string, maxOpenConns, maxIdleConns int) {
	var err error

	DBDriver = "postgres"
	DB, err = sql.Open(DBDriver, dataSourceName)
	if err != nil {
		log.Fatal(err)
	}

	if err = DB.Ping(); err != nil {
		log.Fatal(err)
	}

	log.Printf("Database connected using driver %s", DBDriver)
	DB.SetMaxOpenConns(maxOpenConns)
	DB.SetMaxIdleConns(maxIdleConns)

	createTables()
}

// CloseDB closes the active database connection.
func CloseDB() error {
	if DB == nil {
		return nil
	}
	return DB.Close()
}

func createTables() {
	for _, query := range postgresSchemaQueries() {
		if _, err := DB.Exec(query); err != nil {
			log.Fatal("Failed to create table:", err)
		}
	}

	for _, query := range postgresBackfillQueries() {
		if _, err := DB.Exec(query); err != nil && !isIgnorableMigrationError(err) {
			log.Fatal("Failed to backfill schema:", err)
		}
	}

	for _, query := range postgresIndexQueries() {
		if _, err := DB.Exec(query); err != nil {
			log.Fatal("Failed to create index:", err)
		}
	}

	log.Println("Tables created")
}

func postgresSchemaQueries() []string {
	return []string{
		`CREATE TABLE IF NOT EXISTS users (
			id TEXT PRIMARY KEY,
			name TEXT NOT NULL,
			phone TEXT UNIQUE NOT NULL,
			email TEXT UNIQUE NOT NULL,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS bank_accounts (
			id TEXT PRIMARY KEY,
			user_id TEXT REFERENCES users(id),
			account_number TEXT NOT NULL,
			ifsc TEXT NOT NULL,
			label TEXT NOT NULL DEFAULT 'primary',
			status TEXT NOT NULL DEFAULT 'active',
			balance DOUBLE PRECISION DEFAULT 0,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS vpas (
			id TEXT PRIMARY KEY,
			user_id TEXT REFERENCES users(id),
			account_id TEXT REFERENCES bank_accounts(id),
			vpa TEXT UNIQUE NOT NULL,
			status TEXT NOT NULL DEFAULT 'active',
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS transactions (
			id TEXT PRIMARY KEY,
			from_account_id TEXT,
			to_account_id TEXT,
			from_vpa TEXT,
			to_vpa TEXT,
			merchant_id TEXT,
			merchant_name TEXT,
			amount DOUBLE PRECISION NOT NULL,
			type TEXT NOT NULL,
			status TEXT NOT NULL,
			idempotency_key TEXT UNIQUE,
			reference TEXT,
			fraud_flag INTEGER NOT NULL DEFAULT 0,
			fraud_reason TEXT NOT NULL DEFAULT '',
			settlement_status TEXT NOT NULL DEFAULT 'not_applicable',
			settlement_batch_id TEXT NOT NULL DEFAULT '',
			updated_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP,
			settled_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS webhook_subscriptions (
			id TEXT PRIMARY KEY,
			url TEXT NOT NULL,
			event_type TEXT NOT NULL,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS webhook_deliveries (
			id TEXT PRIMARY KEY,
			subscription_id TEXT REFERENCES webhook_subscriptions(id),
			transaction_id TEXT REFERENCES transactions(id),
			event_type TEXT NOT NULL,
			payload TEXT NOT NULL,
			status TEXT NOT NULL,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS settlement_batches (
			id TEXT PRIMARY KEY,
			batch_reference TEXT UNIQUE NOT NULL,
			transaction_count INTEGER NOT NULL,
			total_amount DOUBLE PRECISION NOT NULL,
			status TEXT NOT NULL,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
		`CREATE TABLE IF NOT EXISTS ledger_entries (
			id TEXT PRIMARY KEY,
			transaction_id TEXT NOT NULL,
			account_id TEXT NOT NULL,
			direction TEXT NOT NULL,
			amount DOUBLE PRECISION NOT NULL,
			state TEXT NOT NULL DEFAULT 'pending',
			materialized_at TIMESTAMPTZ,
			created_at TIMESTAMPTZ DEFAULT CURRENT_TIMESTAMP
		)`,
	}
}

func postgresBackfillQueries() []string {
	return []string{
		`ALTER TABLE ledger_entries ADD COLUMN IF NOT EXISTS state TEXT NOT NULL DEFAULT 'pending'`,
		`ALTER TABLE ledger_entries ADD COLUMN IF NOT EXISTS materialized_at TIMESTAMPTZ`,
	}
}

func postgresIndexQueries() []string {
	return []string{
		`CREATE INDEX IF NOT EXISTS idx_bank_accounts_user_id ON bank_accounts(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_vpas_user_id ON vpas(user_id)`,
		`CREATE INDEX IF NOT EXISTS idx_vpas_account_id ON vpas(account_id)`,
		`CREATE INDEX IF NOT EXISTS idx_transactions_from_account_created_at ON transactions(from_account_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_transactions_type_status_settlement ON transactions(type, status, settlement_status)`,
		`CREATE INDEX IF NOT EXISTS idx_ledger_entries_account_id_created_at ON ledger_entries(account_id, created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_ledger_entries_transaction_id ON ledger_entries(transaction_id)`,
		`CREATE INDEX IF NOT EXISTS idx_ledger_entries_state_materialized_at ON ledger_entries(state, materialized_at)`,
	}
}

func isIgnorableMigrationError(err error) bool {
	if err == nil {
		return false
	}

	message := err.Error()
	return strings.Contains(message, "duplicate column name") ||
		strings.Contains(message, "already exists")
}
