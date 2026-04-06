# Load Testing

This project includes a `k6` load test at `loadtest/k6.js`.

## What it does

- Seeds demo data through `POST /api/v1/dev/seed`
- Hits `GET /health`
- Exercises `POST /api/v1/payments/p2p`
- Checks `GET /api/v1/transactions/status`
- Periodically sends `POST /api/v1/payments/p2m`
- Periodically reads `GET /api/v1/accounts`

## Important note

The load test uses the dev seed endpoint, so the application must be started with:

```bash
ENABLE_DEV_ENDPOINTS=true
```

## Run the app locally

```bash
docker compose -f docker-compose.postgres.yml up --build
```

## Run the load test with k6 installed locally

```bash
k6 run loadtest/k6.js
```

To point at another environment:

```bash
BASE_URL=http://localhost:8081 k6 run loadtest/k6.js
```

## Run the load test with Docker

```bash
docker run --rm -i --network host \
  -v "$PWD/loadtest:/scripts" \
  grafana/k6 run /scripts/k6.js
```

## Tuning

Edit `options.scenarios.payments_load.stages` in `loadtest/k6.js` to change concurrency and test duration.

Current thresholds:

- under 5% request failure rate
- p95 under 750ms
- over 95% successful checks

## Recommended setup

This repo is designed to run load tests against PostgreSQL and Redis:

```bash
docker compose -f docker-compose.postgres.yml up --build
```

Then run:

```bash
k6 run loadtest/k6.js
```

That will target the app on `http://localhost:8081` with PostgreSQL and Redis behind it.

## Large dataset stress testing

Seed PostgreSQL with a larger synthetic dataset:

```bash
DATABASE_URL='postgres://upi:upi@localhost:5432/upi_gateway?sslmode=disable' \
SEED_RESET=true \
SEED_CUSTOMER_COUNT=100000 \
SEED_MERCHANT_COUNT=1000 \
SEED_BATCH_SIZE=1000 \
go run ./cmd/bulk_seed
```

Then run the heavier profile:

```bash
BASE_URL=http://localhost:8081 \
CUSTOMER_COUNT=100000 \
MERCHANT_COUNT=1000 \
k6 run loadtest/stress.js
```

The stress profile ramps to `200` VUs and randomly spreads requests across the seeded customer and merchant accounts.
