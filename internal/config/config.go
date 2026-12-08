package config

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

type Config struct {
	TrustedProxies []netip.Prefix
	DatabaseURL    string
	ListenAddr     string
	PublicOrigin   string
	OTPSecret      string
	ExposeOTP      bool
	SecureCookies  bool
	MCPHTTP        bool

	DigikalaEnabled  bool
	DigikalaBaseURL  string
	DigikalaProxyURL string

	OpenAIBaseURL  string
	OpenAIAPIKey   string // secret: never logged or included in errors
	OpenAIModel    string
	OpenAIProxyURL string
	AIDailyLimit   int

	SpecSourcesProxyURL string
	WikipediaBaseURL    string
	SpecSourceHosts     []string // replaces the manufacturer allowlist; staging only
	Staging             bool
}

// InterviewEnabled reports whether the AI needs interview is on.
func (c Config) InterviewEnabled() bool { return c.AISpecsEnabled() }

// AISpecsEnabled reports whether AI spec reading is on.
func (c Config) AISpecsEnabled() bool { return c.DigikalaEnabled && c.OpenAIAPIKey != "" }

func Read(get func(string) string, deliveryConfigured bool) (Config, error) {
	cfg := Config{
		DatabaseURL:  get("DATABASE_URL"),
		ListenAddr:   get("LISTEN_ADDR"),
		OTPSecret:    get("OTP_SECRET"),
		PublicOrigin: get("PUBLIC_ORIGIN"),
	}
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = ":3000"
	}
	if value := get("EXPOSE_OTP"); value != "" {
		var err error
		cfg.ExposeOTP, err = strconv.ParseBool(value)
		if err != nil {
			return Config{}, errors.New("EXPOSE_OTP must be a boolean")
		}
	}
	if value := get("MCP_HTTP"); value != "" {
		var err error
		cfg.MCPHTTP, err = strconv.ParseBool(value)
		if err != nil {
			return Config{}, errors.New("MCP_HTTP must be a boolean")
		}
	}
	mode := get("APP_ENV")
	if mode != "staging" && mode != "production" {
		return Config{}, errors.New("APP_ENV must be staging or production")
	}
	production := mode == "production"
	if production && cfg.ExposeOTP {
		return Config{}, errors.New("OTP exposure is forbidden in production")
	}
	if !deliveryConfigured && !cfg.ExposeOTP {
		return Config{}, errors.New("SMS delivery is not configured")
	}
	if cfg.DatabaseURL == "" || len(cfg.OTPSecret) < 32 {
		return Config{}, errors.New("DATABASE_URL and an OTP_SECRET of at least 32 bytes are required")
	}
	cfg.PublicOrigin = strings.TrimSuffix(cfg.PublicOrigin, "/")
	origin, err := url.Parse(cfg.PublicOrigin)
	if err != nil || origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.ForceQuery || origin.RawQuery != "" || strings.Contains(cfg.PublicOrigin, "#") || (origin.Scheme != "https" && origin.Scheme != "http") {
		return Config{}, errors.New("PUBLIC_ORIGIN must be an HTTP(S) origin")
	}
	if production && origin.Scheme != "https" {
		return Config{}, errors.New("production requires an HTTPS public origin")
	}
	if raw := strings.TrimSpace(get("TRUSTED_PROXY_CIDRS")); raw != "" {
		for _, value := range strings.Split(raw, ",") {
			network, err := netip.ParsePrefix(strings.TrimSpace(value))
			if err != nil || network.Bits() == 0 {
				return Config{}, errors.New("TRUSTED_PROXY_CIDRS must contain specific CIDR prefixes")
			}
			cfg.TrustedProxies = append(cfg.TrustedProxies, network.Masked())
		}
	}
	cfg.DigikalaEnabled = true
	if value := get("DIGIKALA_ENABLED"); value != "" {
		var err error
		cfg.DigikalaEnabled, err = strconv.ParseBool(value)
		if err != nil {
			return Config{}, errors.New("DIGIKALA_ENABLED must be a boolean")
		}
	}
	cfg.DigikalaBaseURL = strings.TrimSuffix(get("DIGIKALA_BASE_URL"), "/")
	if cfg.DigikalaBaseURL == "" {
		cfg.DigikalaBaseURL = "https://api.digikala.com"
	}
	base, err := url.Parse(cfg.DigikalaBaseURL)
	if err != nil || base.Hostname() == "" || base.User != nil || base.Path != "" || base.ForceQuery || base.RawQuery != "" || strings.Contains(cfg.DigikalaBaseURL, "#") || (base.Scheme != "https" && base.Scheme != "http") {
		return Config{}, errors.New("DIGIKALA_BASE_URL must be an HTTP(S) origin")
	}
	// The proxy URL may carry credentials (user:pass@host), so it is never
	// logged or included in errors.
	if cfg.DigikalaProxyURL = get("DIGIKALA_PROXY_URL"); cfg.DigikalaProxyURL != "" {
		proxy, err := url.Parse(cfg.DigikalaProxyURL)
		if err != nil || proxy.Hostname() == "" || (proxy.Path != "" && proxy.Path != "/") || proxy.RawQuery != "" || strings.Contains(cfg.DigikalaProxyURL, "#") || (proxy.Scheme != "http" && proxy.Scheme != "https") {
			return Config{}, errors.New("DIGIKALA_PROXY_URL must be an HTTP(S) proxy address")
		}
	}
	cfg.OpenAIAPIKey = get("OPENAI_API_KEY")
	cfg.OpenAIModel = get("OPENAI_MODEL")
	if cfg.OpenAIModel == "" {
		cfg.OpenAIModel = "cx/gpt-5.6-luna"
	}
	cfg.OpenAIBaseURL = strings.TrimSuffix(get("OPENAI_BASE_URL"), "/")
	if cfg.OpenAIBaseURL == "" {
		cfg.OpenAIBaseURL = "https://api.openai.com/v1"
	}
	relay, err := url.Parse(cfg.OpenAIBaseURL)
	if err != nil || relay.Hostname() == "" || relay.User != nil || relay.ForceQuery || relay.RawQuery != "" || strings.Contains(cfg.OpenAIBaseURL, "#") || (relay.Scheme != "https" && relay.Scheme != "http") {
		return Config{}, errors.New("OPENAI_BASE_URL must be an HTTP(S) URL without a query")
	}
	if cfg.OpenAIProxyURL = get("OPENAI_PROXY_URL"); cfg.OpenAIProxyURL != "" {
		proxy, err := url.Parse(cfg.OpenAIProxyURL)
		if err != nil || proxy.Hostname() == "" || (proxy.Path != "" && proxy.Path != "/") || proxy.RawQuery != "" || strings.Contains(cfg.OpenAIProxyURL, "#") || (proxy.Scheme != "http" && proxy.Scheme != "https") {
			return Config{}, errors.New("OPENAI_PROXY_URL must be an HTTP(S) proxy address")
		}
	}
	cfg.AIDailyLimit = 500
	if value := get("AI_DAILY_LIMIT"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit < 1 {
			return Config{}, errors.New("AI_DAILY_LIMIT must be a positive integer")
		}
		cfg.AIDailyLimit = limit
	}
	if cfg.SpecSourcesProxyURL = get("SPEC_SOURCES_PROXY_URL"); cfg.SpecSourcesProxyURL != "" {
		proxy, err := url.Parse(cfg.SpecSourcesProxyURL)
		if err != nil || proxy.Hostname() == "" || (proxy.Path != "" && proxy.Path != "/") || proxy.RawQuery != "" || strings.Contains(cfg.SpecSourcesProxyURL, "#") || (proxy.Scheme != "http" && proxy.Scheme != "https") {
			return Config{}, errors.New("SPEC_SOURCES_PROXY_URL must be an HTTP(S) proxy address")
		}
	}
	cfg.WikipediaBaseURL = strings.TrimSuffix(get("WIKIPEDIA_BASE_URL"), "/")
	if cfg.WikipediaBaseURL == "" {
		cfg.WikipediaBaseURL = "https://en.wikipedia.org"
	}
	wiki, err := url.Parse(cfg.WikipediaBaseURL)
	if err != nil || wiki.Hostname() == "" || wiki.User != nil || wiki.Path != "" || wiki.ForceQuery || wiki.RawQuery != "" || strings.Contains(cfg.WikipediaBaseURL, "#") || (wiki.Scheme != "https" && wiki.Scheme != "http") {
		return Config{}, errors.New("WIKIPEDIA_BASE_URL must be an HTTP(S) origin")
	}
	if production && wiki.Scheme != "https" {
		return Config{}, errors.New("WIKIPEDIA_BASE_URL must be HTTPS in production")
	}
	if raw := strings.TrimSpace(get("SPEC_SOURCE_HOSTS")); raw != "" {
		if production {
			return Config{}, errors.New("SPEC_SOURCE_HOSTS is only allowed in staging")
		}
		for _, host := range strings.Split(raw, ",") {
			if host = strings.TrimSpace(host); host != "" {
				cfg.SpecSourceHosts = append(cfg.SpecSourceHosts, host)
			}
		}
	}
	cfg.Staging = !production
	cfg.SecureCookies = origin.Scheme == "https"
	return cfg, nil
}
