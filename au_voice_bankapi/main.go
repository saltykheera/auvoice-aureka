package main

import (
	"context"
	_ "embed"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"bank-backend/internal/config"
	"bank-backend/internal/db"
	"bank-backend/internal/routes"
)

//go:embed openapi.yaml
var openapiSpec []byte

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))

	conn, err := db.Connect()
	if err != nil {
		logger.Error("failed to connect to database", "error", err)
		os.Exit(1)
	}
	defer conn.Close()

	if err := db.InitSchema(conn); err != nil {
		logger.Error("failed to init schema", "error", err)
		os.Exit(1)
	}

	ratesConn, err := db.ConnectRates()
	if err != nil {
		logger.Warn("rates database not connected", "error", err)
	} else {
		defer ratesConn.Close()
	}

	kbConn, err := db.ConnectKB()
	if err != nil {
		logger.Warn("kb database not connected", "error", err)
	} else {
		defer kbConn.Close()
	}

	assetsConn, err := db.ConnectAssets()
	if err != nil {
		logger.Warn("assets kb database not connected", "error", err)
	} else {
		defer assetsConn.Close()
	}

	wealthConn, err := db.ConnectWealth()
	if err != nil {
		logger.Warn("wealth kb database not connected", "error", err)
	} else {
		defer wealthConn.Close()
	}

	cfg := config.Load()
	router := routes.NewRouter(logger, conn, ratesConn, kbConn, assetsConn, wealthConn, openapiSpec)

	srv := &http.Server{
		Addr:         ":" + cfg.Port,
		Handler:      router,
		ReadTimeout:  cfg.ReadTimeout,
		WriteTimeout: cfg.WriteTimeout,
		IdleTimeout:  cfg.IdleTimeout,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("starting mock bank server : http://localhost:3020", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)

	select {
	case sig := <-quit:
		logger.Info("shutting down server", "signal", sig.String())
	case err := <-errCh:
		logger.Error("server error", "error", err)
		os.Exit(1)
	}

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(ctx); err != nil {
		logger.Error("graceful shutdown failed", "error", err)
		os.Exit(1)
	}
	logger.Info("server stopped cleanly")
}
