package main

import (
	"context"
	"errors"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Sveta-1999/blockchain-indexer/internal/api"
	"github.com/Sveta-1999/blockchain-indexer/internal/config"
	"github.com/Sveta-1999/blockchain-indexer/internal/service"
	"github.com/Sveta-1999/blockchain-indexer/internal/storage"
	"github.com/joho/godotenv"
)

func main() {
	log.Println("api starting")

	if err := godotenv.Load(); err != nil {
		log.Println("no .env file, using environment variables")
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatal(err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	repo, err := storage.New(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Fatal(err)
	}
	defer repo.Close()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	svc := service.New(repo)
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           api.NewHandler(repo, svc, logger).Routes(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	// ListenAndServe blocks, so it runs in its own goroutine
	go func() {
		log.Printf("listening on %s", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done() // wait for Ctrl+C / SIGTERM

	log.Println("shutting down: finishing in-flight requests…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil { // stops accepting, waits for running requests
		log.Printf("shutdown: %v", err)
	}
	log.Println("stopped cleanly")
}
