# UPI Gateway

Lightweight Go service that simulates a UPI payment gateway with:

- Bank account management
- VPA management
- P2P and P2M payments
- Transaction status tracking
- Idempotency keys
- Webhook simulation
- Basic fraud rules
- Settlement batch processing

The runtime uses `chi` for HTTP routing, PostgreSQL for persistence, and Redis for idempotency, caching, queue transport, and account locking so the request path remains predictable under load.

## Run locally

```bash
docker compose -f docker-compose.postgres.yml up --build
```

The service starts on `http://localhost:8081` with PostgreSQL and Redis.

Required environment variables when running the app outside Docker Compose:

- `DATABASE_URL`: PostgreSQL DSN
- `REDIS_ADDR`: Redis address used for idempotency, account/VPA caches, queues, and account locks

Optional environment variables:

- `DB_MAX_OPEN_CONNS`: DB connection pool upper bound. Default `25`
- `DB_MAX_IDLE_CONNS`: idle DB connections to keep. Default `25`
- `REDIS_PASSWORD`: optional Redis password
- `REDIS_DB`: Redis DB index. Default `0`
- `PAYMENT_WORKER_COUNT`: accepted/materialize worker count. Default `16`
- `PORT`: HTTP port. Default `8081`
- `ENABLE_DEV_ENDPOINTS`: enables `/api/v1/dev/seed`. Default `true` locally
- `SHUTDOWN_TIMEOUT`: graceful shutdown timeout. Default `10s`

To load demo data in local development:

```bash
curl -X POST http://localhost:8081/api/v1/dev/seed
```

## Deploy with Docker

Build the image:

```bash
docker build -t upi-gateway:latest .
```

Run the container:

```bash
docker run -d \
  --name upi-gateway \
  -p 8081:8081 \
  -e DATABASE_URL='postgres://upi:upi@host.docker.internal:5432/upi_gateway?sslmode=disable' \
  -e REDIS_ADDR=host.docker.internal:6379 \
  -e PORT=8081 \
  -e ENABLE_DEV_ENDPOINTS=false \
  upi-gateway:latest
```

Health check:

```bash
curl http://localhost:8081/health
```

## Run with PostgreSQL and Redis

Start PostgreSQL, Redis, and the app together:

```bash
docker compose -f docker-compose.postgres.yml up --build
```

Or run the app against existing PostgreSQL and Redis instances:

```bash
DATABASE_URL='postgres://upi:upi@localhost:5432/upi_gateway?sslmode=disable' \
DB_MAX_OPEN_CONNS=100 \
DB_MAX_IDLE_CONNS=100 \
REDIS_ADDR=localhost:6379 \
PAYMENT_WORKER_COUNT=32 \
ENABLE_DEV_ENDPOINTS=true \
go run ./cmd
```

## Async architecture

The service always uses Redis-backed async payment processing:

- Redis-backed idempotency reservation before acceptance
- Redis-backed account and VPA caches on the read path
- Redis lists between API acceptance, ledger append, and balance materialization
- Append-only `ledger_entries` as the first persisted balance mutation step
- Asynchronous materialization into `bank_accounts.balance`

The read side continues to serve from the materialized `bank_accounts` table, while writes move through the queued ledger pipeline.

## Bulk seed PostgreSQL for load testing

Generate a large synthetic dataset directly in PostgreSQL:

```bash
DATABASE_URL='postgres://upi:upi@localhost:5432/upi_gateway?sslmode=disable' \
SEED_RESET=true \
SEED_CUSTOMER_COUNT=100000 \
SEED_MERCHANT_COUNT=1000 \
SEED_BATCH_SIZE=1000 \
go run ./cmd/bulk_seed
```

This creates:

- `100,000` customer users
- `100,000` customer bank accounts
- `100,000` customer VPAs
- `1,000` merchant users/accounts/VPAs

ID patterns:

- customer user: `user-customer-000001`
- customer account: `acc-customer-000001`
- customer VPA: `customer000001@upi`
- merchant account: `acc-merchant-000001`
- merchant VPA: `merchant000001@upi`

## Deployment notes

- Dev-only seed endpoint is disabled by default in the container
- The app now shuts down gracefully on `SIGTERM`
- PostgreSQL is the only supported database backend
- Redis is required for idempotency, caching, queue transport, and lock coordination

## API docs

Import [postman_collection.json](/Users/harshvishwakarma/Documents/go/upi-gateway/postman_collection.json) into Postman for example requests and the recommended test flow.

## Load testing

This repo includes a `k6` script at [loadtest/k6.js](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/k6.js) and instructions at [loadtest/README.md](/Users/harshvishwakarma/Documents/go/upi-gateway/loadtest/README.md).

For a project-level summary of load-test scope, bottlenecks faced, and optimizations implemented, see [LOAD_TEST_REPORT.md](/Users/harshvishwakarma/Documents/go/upi-gateway/LOAD_TEST_REPORT.md).

For side-by-side Go vs Node benchmarking with shared k6 profiles and saved result artifacts, see [upi-benchmarks/README.md](/Users/harshvishwakarma/Documents/go/upi-benchmarks/README.md).

Quick start:

```bash
docker compose -f docker-compose.postgres.yml up --build
```

In another terminal:

```bash
k6 run loadtest/k6.js
```

For a larger stress run on the 100k-seeded PostgreSQL dataset:

```bash
BASE_URL=http://localhost:8081 \
CUSTOMER_COUNT=100000 \
MERCHANT_COUNT=1000 \
k6 run loadtest/stress.js
```
