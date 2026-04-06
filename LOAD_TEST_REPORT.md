# Load Test Report

This document summarizes the load-testing approach for the UPI Gateway project, the main bottlenecks we faced, and the optimizations already implemented in the codebase.

Important note:
- The repository includes reproducible load-test scripts and thresholds.
- The repository does not include saved benchmark result exports or historical k6 output files.
- Because of that, this report separates:
- test setup and scenarios that are fully documented in code
- issues clearly identified from the architecture and project notes
- optimizations that are already implemented in the application

## 1. Project Goal

The goal of load testing in this project is to validate that the gateway can:
- serve health and account lookup requests reliably
- process P2P and P2M payment traffic under concurrent load
- preserve idempotency and transaction integrity
- continue performing under larger datasets and mixed read/write traffic

## 2. Load-Test Coverage

The project currently includes three load profiles under [`loadtest/README.md`](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/README.md):

- [`loadtest/k6.js`](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/k6.js)
- [`loadtest/arrival.js`](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/arrival.js)
- [`loadtest/stress.js`](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/stress.js)

### `k6.js` basic mixed validation

This script validates the main API flow with demo seed data:
- seeds demo users through `POST /api/v1/dev/seed`
- checks `GET /health`
- executes `POST /api/v1/payments/p2p`
- validates `GET /api/v1/transactions/status`
- periodically executes `POST /api/v1/payments/p2m`
- periodically reads `GET /api/v1/accounts`

Scenario profile:
- ramp to 10 VUs in 20s
- ramp to 25 VUs for 40s
- ramp down to 0 in 20s

Thresholds:
- `http_req_failed < 5%`
- `p95 http_req_duration < 750ms`
- `checks > 95%`

### `arrival.js` constant-arrival profile

This script is designed for a larger PostgreSQL-backed dataset and simulates steady request arrival:
- default rate: 800 requests/sec
- default duration: 60s
- default pre-allocated VUs: 400
- default max VUs: 1200

Traffic mix:
- 50% P2P payments
- 30% P2M payments
- 20% account lookups

Thresholds:
- `http_req_failed < 5%`
- `p95 http_req_duration < 1000ms`
- `checks > 95%`

### `stress.js` ramping stress profile

This script pushes the system with progressively higher concurrency on large seeded data:
- stage 1: 50 VUs for 30s
- stage 2: 100 VUs for 60s
- stage 3: 200 VUs for 60s
- ramp down: 30s

Traffic mix:
- P2P on every iteration
- P2M on every second iteration
- account lookup on every fifth iteration

Thresholds:
- `http_req_failed < 5%`
- `p95 http_req_duration < 1000ms`
- `checks > 95%`

## 3. Test Environment

### Recommended realistic load-test mode

For meaningful concurrency tests, the project is designed to run with:
- PostgreSQL as the primary database
- Redis for idempotency, caching, queue transport, and account locking
- Redis-backed async payment processing enabled by default

Relevant configuration is described in [`README.md`](/Users/harshvishwakarma/Documents/go/upi-gateway/README.md).

## 4. Problems Faced During Load Testing

Based on the current architecture, code, and repository notes, these were the main problems faced in the project.

### 4.1 Hot-account contention

Payments repeatedly debiting the same payer can create localized contention.

Why it happens:
- high-frequency traffic often targets a smaller subset of accounts
- concurrent balance changes against the same payer amplify lock conflicts and retry pressure

Impact:
- payment processing becomes uneven
- some accounts become hotspots even when the overall system still has headroom

### 4.2 Repeated account and VPA resolution cost

Without caching, the service would repeatedly fetch:
- account records
- VPA records
- idempotency lookups

Impact:
- more read pressure on the database
- additional latency on payment and account-read flows
- more unnecessary round trips during high request volume

### 4.3 Large-dataset realism gap in early tests

The simple seed endpoint is great for quick validation, but it uses a tiny fixed demo dataset.

Impact:
- early load testing could validate correctness
- but not distribution effects seen with large customer populations
- hotspot patterns, larger index scans, and realistic cardinality needed a bigger seed strategy

## 5. Optimizations Implemented in This Project

These optimizations are already present in the codebase and are the main performance improvements delivered in the project.

### 5.1 PostgreSQL-only persistence for realistic concurrent load

What this improves:
- better concurrent write handling
- connection pooling support
- realistic performance testing for write-heavy traffic
- a more production-like persistence layer

Relevant files:
- [`cmd/main.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/cmd/main.go)
- [`internal/common/config.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/common/config.go)
- [`internal/common/db.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/common/db.go)
- [`docker-compose.postgres.yml`](/Users/harshvishwakarma/Documents/go/upi-gateway/docker-compose.postgres.yml)

### 5.2 Configurable DB connection pooling

The application now supports:
- `DB_MAX_OPEN_CONNS`
- `DB_MAX_IDLE_CONNS`

Why this matters:
- PostgreSQL can be tuned for higher concurrency
- the service can avoid underutilizing available DB connections
- the runtime can be matched to the expected load profile

### 5.3 Redis-backed async payment pipeline

One of the biggest optimizations in the project is asynchronous payment processing.

What was introduced:
- request acceptance before full balance materialization
- accepted queue
- materialization queue
- worker pools
- ledger-first processing model

Why this helps:
- removes part of the heavy write work from the synchronous request path
- lowers request latency under payment traffic
- improves throughput under bursty traffic
- allows the system to absorb queueable work instead of blocking every request on immediate balance updates

Relevant files:
- [`internal/payment/service.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/payment/service.go)
- [`internal/payment/repository.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/payment/repository.go)

### 5.4 Ledger-first write model

Instead of only doing direct balance mutation, the async path uses append-only ledger entries first.

What this improves:
- safer staged processing
- clearer transaction lifecycle
- ability to materialize balances asynchronously
- better support for retries and failure handling

### 5.5 Batch materialization

Materialization is not handled one transaction at a time only.

What is optimized:
- transaction IDs are grouped into batches
- pending ledger entries are materialized together
- affected account balances are updated in grouped form

Why this helps:
- reduces repetitive DB overhead
- improves efficiency on queued traffic
- lowers the cost of balance materialization under sustained load

Implementation detail:
- `materializeBatchSize` is currently `128` in [`internal/payment/service.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/payment/service.go)

### 5.6 Redis-backed idempotency reservation

Idempotency is handled using Redis when available.

Why this matters:
- prevents duplicate payment processing under retries
- reduces DB pressure for duplicate request handling
- improves correctness and speed for repeated client submissions

### 5.7 Redis-backed account and VPA caching

The project caches:
- bank accounts
- VPA lookups
- payment-side account resolution
- transaction lookup by idempotency key

Why this helps:
- reduces repeated database reads
- speeds up common lookup paths
- improves mixed read/write load behavior

Relevant files:
- [`internal/account/repository.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/account/repository.go)
- [`internal/payment/repository.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/payment/repository.go)
- [`internal/common/redis.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/common/redis.go)

### 5.8 Redis-backed queue transport and account locking

Redis is also used for:
- accepted payment queues
- materialization queues
- account-level locks

Why this helps:
- reduces in-process-only limitations
- supports more robust async coordination
- protects hot payer accounts from unsafe concurrent processing

### 5.9 Batched participant resolution

The payment repository resolves multiple:
- accounts in one query
- VPAs in one query

Why this helps:
- fewer round trips for participant loading
- faster payment setup for P2P and P2M
- lower read overhead in busy flows

### 5.10 Database indexes for critical access paths

The schema now includes indexes for:
- `bank_accounts.user_id`
- `vpas.user_id`
- `vpas.account_id`
- `transactions(from_account_id, created_at)`
- `transactions(type, status, settlement_status)`
- `ledger_entries(account_id, created_at)`
- `ledger_entries(transaction_id)`
- `ledger_entries(state, materialized_at)`

Why this helps:
- faster account and VPA lookups
- better recent-transaction checks
- faster ledger materialization queries
- improved settlement and status-related filtering

### 5.11 Bulk PostgreSQL seeding for realistic scale tests

The project includes a bulk seed command to create:
- 100,000 customer users/accounts/VPAs
- 1,000 merchant users/accounts/VPAs

Why this matters:
- enables large-cardinality testing
- reduces the gap between toy tests and realistic traffic distribution
- makes the stress and arrival tests more meaningful

Relevant file:
- [`cmd/bulk_seed/main.go`](/Users/harshvishwakarma/Documents/go/upi-gateway/cmd/bulk_seed/main.go)

## 6. Summary Report

### What worked well

- The project has good load-test coverage for mixed traffic, constant arrival, and stress ramps.
- The architecture evolved in the right direction for scale: PostgreSQL, Redis, async processing, and ledger-based materialization.
- The codebase includes practical tuning knobs for connection counts, worker counts, queue size, and shutdown behavior.

### Main bottlenecks identified

- SQLite is the main limiting factor for concurrent write tests.
- Synchronous balance mutation is more expensive than the async path during heavy traffic.
- Hot payer accounts can still become contention points even after broader optimizations.

### Main optimizations delivered

- PostgreSQL migration path
- connection-pool tuning
- async payment workers
- ledger-first processing
- batched materialization
- Redis caching
- Redis idempotency reservation
- Redis queue transport
- account-level lock coordination
- database indexing
- large-scale seeding support

## 7. Recommended Next Steps

To make this report stronger with measurable evidence, the next iteration should save actual k6 outputs for each environment.

Recommended additions:
- capture baseline SQLite test results
- capture PostgreSQL-only results
- capture PostgreSQL + Redis + async mode results
- compare throughput, p95 latency, and failure rate side by side
- store result artifacts in version control or CI artifacts

## 8. Suggested Test Matrix

The most useful comparison matrix for this project is:

- SQLite + sync mode
- PostgreSQL + sync mode
- PostgreSQL + Redis + async mode
- PostgreSQL + Redis + async mode + 100k dataset

Key metrics to compare:
- requests/sec
- p50 latency
- p95 latency
- error rate
- queue behavior under burst load
- payment acceptance rate vs completion rate
