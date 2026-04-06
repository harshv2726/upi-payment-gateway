SHELL := /bin/zsh

APP_NAME := upi-gateway
BASE_URL ?= http://localhost:8081
DATABASE_URL ?= postgres://upi:upi@localhost:5432/upi_gateway?sslmode=disable
REDIS_ADDR ?= localhost:6379
CUSTOMER_COUNT ?= 100000
MERCHANT_COUNT ?= 1000

.PHONY: help fmt test run compose-up compose-down logs seed-demo seed-bulk load-basic load-arrival load-stress-800

help:
	@echo "Available targets:"
	@echo "  make fmt              - format Go source files"
	@echo "  make test             - run Go test suite"
	@echo "  make run              - run the API locally against PostgreSQL + Redis"
	@echo "  make compose-up       - start PostgreSQL, Redis, and the API with Docker Compose"
	@echo "  make compose-down     - stop Docker Compose services"
	@echo "  make logs             - tail application logs from Docker Compose"
	@echo "  make seed-demo        - load deterministic demo data through the dev endpoint"
	@echo "  make seed-bulk        - bulk seed PostgreSQL with CUSTOMER_COUNT and MERCHANT_COUNT"
	@echo "  make load-basic       - run the basic mixed k6 profile"
	@echo "  make load-arrival     - run the constant-arrival k6 profile"
	@echo "  make load-stress-800  - run the 800-VU stress profile"

fmt:
	gofmt -w ./cmd ./internal

test:
	GOCACHE=/tmp/go-build go test ./...

run:
	DATABASE_URL='$(DATABASE_URL)' \
	REDIS_ADDR='$(REDIS_ADDR)' \
	ENABLE_DEV_ENDPOINTS=true \
	GOCACHE=/tmp/go-build \
	go run ./cmd

compose-up:
	docker compose -f docker-compose.postgres.yml up --build -d

compose-down:
	docker compose -f docker-compose.postgres.yml down

logs:
	docker compose -f docker-compose.postgres.yml logs -f app

seed-demo:
	curl -X POST $(BASE_URL)/api/v1/dev/seed

seed-bulk:
	DATABASE_URL='$(DATABASE_URL)' \
	SEED_RESET=true \
	SEED_CUSTOMER_COUNT=$(CUSTOMER_COUNT) \
	SEED_MERCHANT_COUNT=$(MERCHANT_COUNT) \
	SEED_BATCH_SIZE=2000 \
	GOCACHE=/tmp/go-build \
	go run ./cmd/bulk_seed

load-basic:
	BASE_URL=$(BASE_URL) k6 run loadtest/k6.js

load-arrival:
	BASE_URL=$(BASE_URL) \
	CUSTOMER_COUNT=$(CUSTOMER_COUNT) \
	MERCHANT_COUNT=$(MERCHANT_COUNT) \
	RATE=800 \
	PRE_ALLOCATED_VUS=400 \
	MAX_VUS=1200 \
	k6 run loadtest/arrival.js

load-stress-800:
	BASE_URL=$(BASE_URL) \
	CUSTOMER_COUNT=$(CUSTOMER_COUNT) \
	MERCHANT_COUNT=$(MERCHANT_COUNT) \
	STAGE1_TARGET=200 \
	STAGE2_TARGET=400 \
	STAGE3_TARGET=800 \
	STAGE1_DURATION=30s \
	STAGE2_DURATION=60s \
	STAGE3_DURATION=60s \
	RAMP_DOWN_DURATION=30s \
	k6 run loadtest/stress.js
