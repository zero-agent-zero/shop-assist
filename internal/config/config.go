package config

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

type Config struct {
	DatabaseURL   string
	ListenAddr    string
	PublicOrigin  string
	OTPSecret     string
	ExposeOTP     bool
	SecureCookies bool
}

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
	cfg.SecureCookies = origin.Scheme == "https"
	return cfg, nil
}
