FROM golang:1.22-bookworm AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /bin/upi-gateway ./cmd

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates wget \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app

RUN useradd --create-home --shell /usr/sbin/nologin appuser \
    && chown -R appuser:appuser /app

COPY --from=builder /bin/upi-gateway /usr/local/bin/upi-gateway

USER appuser

ENV PORT=8081
ENV ENABLE_DEV_ENDPOINTS=false
ENV SHUTDOWN_TIMEOUT=10s

EXPOSE 8081

ENTRYPOINT ["/usr/local/bin/upi-gateway"]
