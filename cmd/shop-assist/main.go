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

	"shop-assist/internal/auth"
	"shop-assist/internal/config"
	"shop-assist/internal/httpapp"
	"shop-assist/internal/postgres"
	"shop-assist/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || (os.Args[1] != "migrate" && os.Args[1] != "seed") {
			return errors.New("usage: shop-assist [migrate|seed]")
		}
		if os.Getenv("DATABASE_URL") == "" {
			return errors.New("DATABASE_URL is required")
		}
		db, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		defer db.Close()
		if os.Args[1] == "migrate" {
			if err := db.Migrate(ctx); err != nil {
				return errors.New("database migration failed")
			}
			return nil
		}
		if err := db.Seed(ctx); err != nil {
			return errors.New("catalog seed failed")
		}
		return nil
	}

	// Supply the approved SMS adapter here once its provider is configured.
	var sender auth.Sender
	cfg, err := config.Read(os.Getenv, sender != nil)
	if err != nil {
		return err
	}
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	if err := db.Ready(ctx); err != nil {
		return errors.New("database unavailable or migrations required")
	}
	service, err := auth.New(db, cfg.OTPSecret, sender, cfg.ExposeOTP)
	if err != nil {
		return err
	}
	assets, err := web.Assets()
	if err != nil {
		return err
	}
	api := http.NewServeMux()
	httpapp.RegisterAuth(api, service, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterBuilds(api, db, service, cfg.PublicOrigin, cfg.SecureCookies)
	handler := httpapp.NewRouter(assets, api, db.Ready)
	return serve(cfg.ListenAddr, httpapp.WithTrustedProxies(handler, cfg.TrustedProxies))
}

func serve(addr string, handler http.Handler) error {
	server := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}
