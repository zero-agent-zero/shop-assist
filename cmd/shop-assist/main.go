package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"shop-assist/internal/aiquota"
	"shop-assist/internal/auth"
	"shop-assist/internal/config"
	"shop-assist/internal/httpapp"
	"shop-assist/internal/interview"
	"shop-assist/internal/llm"
	"shop-assist/internal/mcp"
	"shop-assist/internal/partcheck"
	"shop-assist/internal/partfill"
	"shop-assist/internal/partmatch"
	"shop-assist/internal/postgres"
	"shop-assist/internal/pricing"
	"shop-assist/internal/shop"
	"shop-assist/internal/shop/digikala"
	"shop-assist/internal/shop/technolife"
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
		// Logs must not use stdout in an MCP stdio session.
		log.SetOutput(os.Stderr)
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		if os.Getenv("DATABASE_URL") == "" {
			return errors.New("DATABASE_URL is required for MCP")
		}
		db, err := postgres.Open(ctx, os.Getenv("DATABASE_URL"))
		if err != nil {
			return err
		}
		defer db.Close()
		ready, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		if err := db.Ready(ready); err != nil {
			return errors.New("database unavailable or migrations required")
		}
		return mcp.New(db.Catalog, version).ServeStdio(ctx, os.Stdin, os.Stdout)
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
	// Offer tokens stay verifiable whatever shops are enabled, so saved
	// snapshots can still be saved again; only search and refresh need shops.
	signer := pricing.NewSigner(cfg.OTPSecret)
	shops, err := buildShops(cfg.Shops)
	if err != nil {
		return err
	}
	// One daily AI budget is shared by spec reads, the interview and learning.
	daily := aiquota.NewDaily(cfg.AIDailyLimit, time.Now)
	appCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var reader *specread.Reader
	var suggester httpapp.Suggester
	var check httpapp.PartChecker // nil without AI: searches then store no new parts
	var match httpapp.PartMatcher // nil without AI: parts join by title key only
	var fill httpapp.PartFiller   // nil without AI: parts show the shops their search returned
	if cfg.AISpecsEnabled() {
		// Each caller bounds its own calls with a context; this is only a backstop.
		chat, err := llm.New(llm.Options{BaseURL: cfg.OpenAIBaseURL, APIKey: cfg.OpenAIAPIKey, Model: cfg.OpenAIModel, FallbackModels: cfg.OpenAIFallbackModels, ProxyURL: cfg.OpenAIProxyURL, Timeout: 60 * time.Second})
		if err != nil {
			return err
		}
		checker := partcheck.New(partcheck.Options{Chat: chat, Store: db, Allow: daily.Allow})
		check = checker
		matcher := partmatch.New(partmatch.Options{Chat: chat, Store: db, Allow: daily.Allow})
		match = matcher
		filler := partfill.New(partfill.Options{Shops: shops, Store: db, Match: matcher, Chat: chat, Allow: daily.Allow})
		go filler.Run(appCtx)
		go filler.Sweep(appCtx)
		fill = filler
		readerOptions := specread.Options{Chat: chat, Store: db, Model: cfg.OpenAIModel}
		if cfg.WebSpecLookup {
			domains := append(append([]string(nil), cfg.WebSpecMakerDomains...), cfg.SpecSourceHosts...)
			readerOptions.Web = specread.NewWebLookup(chat, domains)
			readerOptions.Tables = shops // reads a shop's table when no maker page has the specs
		}
		reader = specread.NewReader(readerOptions)
		if cfg.WebSpecLookup {
			go reader.RunWebQueue(appCtx, daily.Allow)
		}
		if cfg.InterviewEnabled() {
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
			options := interview.Options{
				Chat: chat, Shops: shops, Parts: db, Check: checker, Match: partmatch.New(partmatch.Options{Store: db, StoredOnly: true}), Fill: filler,
				Reader: reader, Signer: signer, Learner: queue, Now: time.Now,
				Choices: db, ChoicesRefresh: cfg.ChoicesRefresh,
			}
			if cfg.InterviewAgent {
				options.Agent = chat
			}
			s := interview.NewSuggester(options)
			go s.RunChoices(appCtx)
			suggester = s
		}
	}
	api := http.NewServeMux()
	httpapp.RegisterAuth(api, service, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterBuilds(api, db, service, signer, cfg.PublicOrigin, cfg.SecureCookies)
	httpapp.RegisterCheckedPrices(api, shops, signer, cfg.PublicOrigin, db, check, match, fill)
	httpapp.RegisterSpecs(api, shops, reader, signer, cfg.PublicOrigin, daily)
	httpapp.RegisterInterview(api, suggester, cfg.PublicOrigin, daily, cfg.InterviewBuildsPerHour)
	httpapp.RegisterFeatures(api, httpapp.Features{Shops: shops.Codes(), AISpecs: reader != nil, Interview: suggester != nil})
	var handler http.Handler = httpapp.NewRouter(assets, api, db.Ready, shops.ImageHosts())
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

const usage = "usage: shop-assist [migrate|mcp]"

// shopFactories builds each shop's client from its configuration. A new shop
// adds one entry here and its client package; nothing else changes.
var shopFactories = map[string]func(shop.Options) (shop.Client, error){
	digikala.Code: func(o shop.Options) (shop.Client, error) {
		if o.BaseURL == "" {
			o.BaseURL = "https://api.digikala.com"
		}
		return digikala.New(digikala.Options{BaseURL: o.BaseURL, ProxyURL: o.ProxyURL})
	},
	technolife.Code: func(o shop.Options) (shop.Client, error) {
		return technolife.New(technolife.Options{BaseURL: o.BaseURL, ProxyURL: o.ProxyURL})
	},
}

// buildShops creates the registry of the configured shops.
func buildShops(configured []config.Shop) (*shop.Registry, error) {
	clients := make([]shop.Client, 0, len(configured))
	for _, c := range configured {
		factory, ok := shopFactories[c.Code]
		if !ok {
			return nil, fmt.Errorf("unknown shop %q in SHOPS", c.Code)
		}
		client, err := factory(shop.Options{BaseURL: c.BaseURL, ProxyURL: c.ProxyURL})
		if err != nil {
			return nil, fmt.Errorf("shop %s: %w", c.Code, err)
		}
		clients = append(clients, client)
	}
	return shop.NewRegistry(clients...)
}

// runCommand runs an owner command that needs only the database.
func runCommand(ctx context.Context, args []string) error {
	if len(args) != 1 || args[0] != "migrate" {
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
	if err := db.Migrate(ctx); err != nil {
		return errors.New("database migration failed")
	}
	return nil
}
