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

	"shop-assist/internal/aiquota"
	"shop-assist/internal/auth"
	"shop-assist/internal/config"
	"shop-assist/internal/digikala"
	"shop-assist/internal/httpapp"
	"shop-assist/internal/llm"
	"shop-assist/internal/mcp"
	"shop-assist/internal/postgres"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
	"shop-assist/web"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

func run() error {
	if len(os.Args) == 2 && os.Args[1] == "mcp" {
		// The stdio MCP server reads the embedded catalog and needs no database,
		// so desktop AI clients can launch it directly. Logs must not use stdout.
		log.SetOutput(os.Stderr)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return mcp.New(mcp.EmbeddedSource, version).ServeStdio(ctx, os.Stdin, os.Stdout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if len(os.Args) > 1 {
		if len(os.Args) != 2 || (os.Args[1] != "migrate" && os.Args[1] != "seed") {
			return errors.New("usage: shop-assist [migrate|seed|mcp]")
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
	// Quotes stay verifiable when Digikala is disabled, so saved snapshots
	// can still be saved again; only search and refresh need the source.
	signer := pricing.NewSigner(cfg.OTPSecret)
	var source pricing.PriceSource
	var specSource pricing.SpecSource
	if cfg.DigikalaEnabled {
		client, err := digikala.New(digikala.Options{BaseURL: cfg.DigikalaBaseURL, ProxyURL: cfg.DigikalaProxyURL})
		if err != nil {
			return err
		}
		source = client
		specSource = client
	}
	var reader *specread.Reader
	if cfg.AISpecsEnabled() {
		chat, err := llm.New(llm.Options{BaseURL: cfg.OpenAIBaseURL, APIKey: cfg.OpenAIAPIKey, Model: cfg.OpenAIModel, ProxyURL: cfg.OpenAIProxyURL})
		if err != nil {
			return err
		}
		reader = specread.NewReader(specread.Options{Chat: chat, Store: db, Model: cfg.OpenAIModel})
	}
	api := http.NewServeMux()
	httpapp.RegisterAuth(api, service, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterBuilds(api, db, service, signer, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterPrices(api, source, signer, cfg.PublicOrigin)
	httpapp.RegisterSpecs(api, specSource, reader, signer, cfg.PublicOrigin, aiquota.NewDaily(cfg.AIDailyLimit, time.Now))
	httpapp.RegisterFeatures(api, httpapp.Features{Digikala: source != nil, AISpecs: reader != nil})
	var handler http.Handler = httpapp.NewRouter(assets, api, db.Ready)
	if cfg.MCPHTTP {
		root := http.NewServeMux()
		root.Handle("/mcp", mcp.New(db.Catalog, version).HTTPHandler(cfg.PublicOrigin))
		root.Handle("/", handler)
		handler = root
	}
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
