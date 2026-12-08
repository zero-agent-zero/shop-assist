package main

import (
	"context"
	"errors"
	"fmt"
	"io"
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
	"shop-assist/internal/interview"
	"shop-assist/internal/llm"
	"shop-assist/internal/mcp"
	"shop-assist/internal/postgres"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
	"shop-assist/internal/specsource"
	"shop-assist/internal/specverify"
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
		return runCommand(ctx, os.Args[1:])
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
	// One daily AI budget is shared by spec reads, the interview and learning.
	daily := aiquota.NewDaily(cfg.AIDailyLimit, time.Now)
	appCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var reader *specread.Reader
	var chatter specread.Chatter
	var suggester httpapp.Suggester
	if cfg.AISpecsEnabled() {
		chat, err := llm.New(llm.Options{BaseURL: cfg.OpenAIBaseURL, APIKey: cfg.OpenAIAPIKey, Model: cfg.OpenAIModel, ProxyURL: cfg.OpenAIProxyURL})
		if err != nil {
			return err
		}
		reader = specread.NewReader(specread.Options{Chat: chat, Store: db, Model: cfg.OpenAIModel})
		if cfg.InterviewEnabled() && source != nil {
			pages, err := specsource.New(specsource.Options{
				Hosts:            cfg.SpecSourceHosts,
				WikipediaBaseURL: cfg.WikipediaBaseURL,
				ProxyURL:         cfg.SpecSourcesProxyURL,
				AllowHTTP:        cfg.Staging && (len(cfg.SpecSourceHosts) > 0 || cfg.WikipediaHTTP),
				UserAgent:        "shop-assist/1.0 (+" + cfg.PublicOrigin + ")",
			})
			if err != nil {
				return err
			}
			learnQuota := aiquota.NewDaily(max(1, cfg.AIDailyLimit/4), time.Now)
			queue := specverify.NewQueue(specverify.NewVerifier(chat, pages), db, aiquota.Both(learnQuota, daily), time.Now)
			go queue.Run(appCtx)
			chatter = chat
			suggester = interview.NewSuggester(interview.Options{
				Chat: chat, Catalog: db, Prices: source, Tables: specSource,
				Reader: reader, Signer: signer, Learner: queue, Now: time.Now,
			})
		}
	}
	api := http.NewServeMux()
	httpapp.RegisterAuth(api, service, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterBuilds(api, db, service, signer, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterPrices(api, source, signer, cfg.PublicOrigin)
	httpapp.RegisterSpecs(api, specSource, reader, signer, cfg.PublicOrigin, daily)
	httpapp.RegisterInterview(api, chatter, suggester, cfg.PublicOrigin, daily)
	httpapp.RegisterFeatures(api, httpapp.Features{Digikala: source != nil, AISpecs: reader != nil, Interview: suggester != nil})
	var handler http.Handler = httpapp.NewRouter(assets, api, db.Ready)
	if cfg.MCPHTTP {
		root := http.NewServeMux()
		root.Handle("/mcp", mcp.New(db.Catalog, version).HTTPHandler(cfg.PublicOrigin))
		root.Handle("/", handler)
		handler = root
	}
	return serve(appCtx, cfg.ListenAddr, httpapp.WithTrustedProxies(handler, cfg.TrustedProxies))
}

func serve(ctx context.Context, addr string, handler http.Handler) error {
	server := &http.Server{
		Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second,
	}
	errs := make(chan error, 1)
	go func() { errs <- server.ListenAndServe() }()
	select {
	case err := <-errs:
		return err
	case <-ctx.Done():
		// A suggestion may run for 45-50 s; give it time to finish.
		shutdown, cancel := context.WithTimeout(context.Background(), 55*time.Second)
		defer cancel()
		return server.Shutdown(shutdown)
	}
}

const usage = "usage: shop-assist [migrate|seed|mcp|catalog learned|catalog remove <id>|catalog unmatch <id>]"

// runCommand runs an owner command that needs only the database.
func runCommand(ctx context.Context, args []string) error {
	valid := (len(args) == 1 && (args[0] == "migrate" || args[0] == "seed")) ||
		(len(args) == 2 && args[0] == "catalog" && args[1] == "learned") ||
		(len(args) == 3 && args[0] == "catalog" && (args[1] == "remove" || args[1] == "unmatch"))
	if !valid {
		return errors.New(usage)
	}
	if os.Getenv("DATABASE_URL") == "" {
		return errors.New("DATABASE_URL is required")
	}
	db, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		return err
	}
	defer db.Close()
	switch args[0] {
	case "migrate":
		if err := db.Migrate(ctx); err != nil {
			return errors.New("database migration failed")
		}
	case "seed":
		if err := db.Seed(ctx); err != nil {
			return errors.New("catalog seed failed")
		}
	default:
		return catalogCommand(ctx, db, args[1:], os.Stdout)
	}
	return nil
}

func catalogCommand(ctx context.Context, db *postgres.Store, args []string, out io.Writer) error {
	switch args[0] {
	case "learned":
		parts, err := db.LearnedParts(ctx)
		if err != nil {
			return errors.New("could not list learned parts")
		}
		for _, p := range parts {
			learnedAt := ""
			if p.LearnedAt != nil {
				learnedAt = p.LearnedAt.Format(time.RFC3339)
			}
			fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n", p.ID, p.Manufacturer, p.Model, p.SourceURL, learnedAt)
		}
	case "remove":
		switch err := db.RemoveLearnedPart(ctx, args[1]); {
		case errors.Is(err, postgres.ErrNotLearned):
			return errors.New("not a learned catalog part")
		case errors.Is(err, postgres.ErrPartInUse):
			return errors.New("catalog part is used by saved builds")
		case err != nil:
			return errors.New("could not remove the part")
		}
	case "unmatch":
		cleared, err := db.ClearCatalogMatch(ctx, args[1])
		if err != nil {
			return errors.New("could not clear the match")
		}
		if !cleared {
			return errors.New("no Digikala match to clear for that part")
		}
	}
	return nil
}
