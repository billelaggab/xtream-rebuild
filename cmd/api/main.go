package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"xtream-rebuild/internal/api"
	"xtream-rebuild/internal/platform/config"
	"xtream-rebuild/internal/platform/db"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg := config.Load()

	conn, err := db.Open(ctx, cfg.DBDSN)
	if err != nil {
		log.Fatalf("database connection failed: %v", err)
	}
	defer conn.Close()

	if err := db.Migrate(ctx, conn, cfg.MigrationsDir); err != nil {
		log.Fatalf("database migration failed: %v", err)
	}
	if err := api.Bootstrap(ctx, conn, cfg); err != nil {
		log.Fatalf("bootstrap failed: %v", err)
	}

	srv := api.New(conn, cfg)
	go srv.RunMaintenance(ctx)
	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("xtream-rebuild api listening on %s", cfg.Addr)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("api server error: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		log.Printf("api shutdown error: %v", err)
	}
}
