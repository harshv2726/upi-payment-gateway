package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	"upi-gateway/internal/account"
	"upi-gateway/internal/common"
	"upi-gateway/internal/payment"
	"upi-gateway/internal/seed"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

func main() {
	cfg := common.LoadConfig()
	if cfg.DatabaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	if cfg.RedisAddr == "" {
		log.Fatal("REDIS_ADDR is required")
	}

	common.InitDB(cfg.DatabaseURL, cfg.DBMaxOpenConns, cfg.DBMaxIdleConns)
	defer common.CloseDB()

	if err := common.InitRedis(cfg.RedisAddr, cfg.RedisPassword, cfg.RedisDB); err != nil {
		log.Fatalf("failed to connect redis: %v", err)
	}
	defer common.CloseRedis()
	log.Printf("Redis connected at %s", cfg.RedisAddr)

	// Initialize account service
	repo := account.NewRepository()
	service := account.NewService(repo)
	handler := account.NewHandler(service)

	// Initialize payment service
	paymentRepo := payment.NewRepository()
	paymentService := payment.NewService(paymentRepo, payment.Config{
		WorkerCount: cfg.PaymentWorkerCount,
	})
	defer paymentService.Close()
	paymentHandler := payment.NewHandler(paymentService)
	seedHandler := seed.NewHandler()

	router := chi.NewRouter()
	router.Use(middleware.RequestID)
	router.Use(middleware.RealIP)
	router.Use(middleware.Recoverer)
	router.Use(middleware.Timeout(60 * time.Second))

	// Health check endpoint
	router.Get("/health", func(w http.ResponseWriter, r *http.Request) {
		common.JSONResponse(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	router.Route("/api/v1", func(r chi.Router) {
		r.HandleFunc("/accounts", handler.HandleAccounts)
		r.HandleFunc("/vpas", handler.HandleVPAs)
		r.HandleFunc("/payments/p2p", paymentHandler.HandleP2P)
		r.HandleFunc("/payments/p2m", paymentHandler.HandleP2M)
		r.HandleFunc("/transactions/status", paymentHandler.HandleTransactionStatus)
		r.HandleFunc("/webhooks", paymentHandler.HandleWebhooks)
		r.HandleFunc("/webhooks/simulate", paymentHandler.HandleWebhookSimulation)
		r.HandleFunc("/settlements/run", paymentHandler.HandleSettlement)
		if cfg.EnableDevEndpoints {
			r.HandleFunc("/dev/seed", seedHandler.HandleSeed)
		}
	})

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: router,
	}

	log.Printf("Starting UPI Gateway on :%s", cfg.Port)

	go func() {
		if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	log.Println("Shutdown signal received")

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := server.Shutdown(ctx); err != nil {
		log.Fatal(err)
	}

	log.Println("UPI Gateway stopped cleanly")
}
