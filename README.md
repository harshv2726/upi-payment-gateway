# UPI Gateway

A production-style Go service that simulates a UPI payment gateway with a PostgreSQL + Redis backend, asynchronous payment materialization, idempotent writes, and reproducible load-test workflows.

## Why This Project Stands Out

- Go HTTP service built on `chi` with a small, readable codebase
- PostgreSQL persistence with explicit schema bootstrapping and raw SQL on the hot path
- Redis-backed idempotency, account locking, caching, and queue transport
- Ledger-first async payment pipeline instead of naive balance mutation in-request
- Deterministic demo seed flow and bulk synthetic seeding for large load tests
- k6 profiles for basic validation, constant-arrival traffic, and ramped stress testing

## Core Capabilities

- bank account management
- VPA management
- P2P payments
- P2M merchant payments
- transaction status lookups
- webhook simulation
- basic fraud rules
- settlement batch processing

## Architecture Snapshot

The runtime is intentionally simple:

- API layer: `chi` router with request ID, recovery, and timeout middleware
- Primary store: PostgreSQL
- Coordination layer: Redis
- Write model: accepted transaction -> ledger append -> async balance materialization
- Read model: materialized account balances with Redis-assisted read-path caching

This keeps request handling understandable while still showing interviewer-friendly system design choices such as idempotency reservations, queue-backed processing, and separation between acceptance and materialization.

## Repo Layout

- [cmd/main.go](/Users/harshvishwakarma/Documents/go/upi-gateway/cmd/main.go): application entrypoint
- [cmd/bulk_seed/main.go](/Users/harshvishwakarma/Documents/go/upi-gateway/cmd/bulk_seed/main.go): large-scale PostgreSQL seeder
- [internal/account](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/account): account and VPA domain
- [internal/payment](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/payment): payment workflow, queueing, ledger, settlement
- [internal/common](/Users/harshvishwakarma/Documents/go/upi-gateway/internal/common): config, DB, Redis, response helpers
- [loadtest](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest): k6 scripts and load-test notes

## Quick Start

Start PostgreSQL, Redis, and the API:

```bash
make compose-up
```

Seed deterministic demo data:

```bash
make seed-demo
```

Run the basic mixed load profile:

```bash
make load-basic
```

Stop the stack:

```bash
make compose-down
```

The API listens on `http://localhost:8081`.

## Useful Commands

The project includes a [Makefile](/Users/harshvishwakarma/Documents/go/upi-gateway/Makefile) so reviewers can see the intended workflows quickly.

- `make fmt`: format the Go source
- `make test`: run Go tests
- `make run`: run the API directly against local PostgreSQL and Redis
- `make compose-up`: start the full stack
- `make seed-bulk CUSTOMER_COUNT=300000`: bulk seed PostgreSQL
- `make load-arrival`: run the constant-arrival k6 profile
- `make load-stress-800 CUSTOMER_COUNT=300000`: run the 800-VU stress profile

## Configuration

Required environment variables when running outside Docker Compose:

- `DATABASE_URL`: PostgreSQL DSN
- `REDIS_ADDR`: Redis address used for idempotency, caches, queue transport, and account locks

Optional environment variables:

- `DB_MAX_OPEN_CONNS`: database connection pool upper bound. Default `25`
- `DB_MAX_IDLE_CONNS`: idle connections to keep. Default `25`
- `REDIS_PASSWORD`: Redis password
- `REDIS_DB`: Redis DB index. Default `0`
- `PAYMENT_WORKER_COUNT`: accepted/materialize worker count. Default `16`
- `PORT`: HTTP port. Default `8081`
- `ENABLE_DEV_ENDPOINTS`: enables `/api/v1/dev/seed`. Default `true` locally
- `SHUTDOWN_TIMEOUT`: graceful shutdown timeout. Default `10s`

See [.env.example](/Users/harshvishwakarma/Documents/go/upi-gateway/.env.example) for a complete local template.

## Load Testing

This repo includes three k6 profiles:

- [loadtest/k6.js](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/k6.js): basic mixed-flow validation
- [loadtest/arrival.js](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/arrival.js): constant-arrival traffic
- [loadtest/stress.js](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/stress.js): ramped VU stress profile

Recent verified run on this codebase:

- dataset: `300,000` customers and `1,000` merchants
- peak load: `800` VUs
- duration: `3 minutes`
- total requests: `104,487`
- request failure rate: `0.00%`
- p95 latency: `277.35ms`

For more detail, see [loadtest/README.md](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/README.md) and [LOAD_TEST_REPORT.md](/Users/harshvishwakarma/Documents/go/upi-gateway/LOAD_TEST_REPORT.md).

## API Notes

- Health check: `GET /health`
- Dev seed endpoint: `POST /api/v1/dev/seed`
- Example request flows are available in [postman_collection.json](/Users/harshvishwakarma/Documents/go/upi-gateway/postman_collection.json)

## Engineering Notes

Some deliberate design choices in this project:

- Payments are accepted first and materialized asynchronously, which keeps the request path lighter under bursty write traffic.
- Redis is used for multiple coordination concerns: idempotency reservations, payer account locks, queue transport, and read-path caching.
- Raw SQL is used intentionally on the hot path to keep data access explicit and predictable during load testing.
- The current implementation optimizes for clarity and reproducibility over production completeness.

Natural next steps for further hardening would include:

- versioned schema migrations instead of startup-time schema bootstrapping
- stronger authn/authz and request signing around payment APIs and webhook flows
- richer observability with metrics, tracing, and structured audit trails
- stronger failure recovery semantics around queues, retries, and dead-letter handling
