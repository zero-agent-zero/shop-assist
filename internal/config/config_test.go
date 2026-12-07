package config

import (
	"strings"
	"testing"
)

func TestProductionRejectsOTPExposureOrMissingDelivery(t *testing.T) {
	env := map[string]string{
		"APP_ENV":       "production",
		"PUBLIC_ORIGIN": "https://shop.example",
		"DATABASE_URL":  "postgres://db/example",
		"OTP_SECRET":    strings.Repeat("x", 32),
		"EXPOSE_OTP":    "true",
	}
	read := func(key string) string { return env[key] }
	if _, err := Read(read, true); err == nil {
		t.Fatal("allowed production OTP exposure")
	}
	delete(env, "EXPOSE_OTP")
	if _, err := Read(read, false); err == nil {
		t.Fatal("allowed production without SMS")
	}
	cfg, err := Read(read, true)
	if err != nil || !cfg.SecureCookies || cfg.ExposeOTP {
		t.Fatalf("configuration: %+v, %v", cfg, err)
	}
}

func TestDigikalaSettings(t *testing.T) {
	read := func(extra map[string]string) (Config, error) {
		env := map[string]string{
			"APP_ENV":       "staging",
			"PUBLIC_ORIGIN": "https://shop.example",
			"DATABASE_URL":  "postgres://db/example",
			"OTP_SECRET":    strings.Repeat("x", 32),
			"EXPOSE_OTP":    "true",
		}
		for key, value := range extra {
			env[key] = value
		}
		return Read(func(key string) string { return env[key] }, true)
	}
	cfg, err := read(nil)
	if err != nil || !cfg.DigikalaEnabled || cfg.DigikalaBaseURL != "https://api.digikala.com" || cfg.DigikalaProxyURL != "" {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"DIGIKALA_ENABLED": "false"})
	if err != nil || cfg.DigikalaEnabled {
		t.Fatalf("disabled: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"DIGIKALA_BASE_URL": "http://127.0.0.1:9000/", "DIGIKALA_PROXY_URL": "http://10.0.0.1:3128"})
	if err != nil || cfg.DigikalaBaseURL != "http://127.0.0.1:9000" || cfg.DigikalaProxyURL != "http://10.0.0.1:3128" {
		t.Fatalf("custom: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"DIGIKALA_PROXY_URL": "http://user:pa%40ss@10.0.0.1:3128"})
	if err != nil || cfg.DigikalaProxyURL != "http://user:pa%40ss@10.0.0.1:3128" {
		t.Fatalf("authenticated proxy rejected: %v", err)
	}
	for name, env := range map[string]map[string]string{
		"bad boolean":  {"DIGIKALA_ENABLED": "maybe"},
		"not a url":    {"DIGIKALA_BASE_URL": "not-a-url"},
		"base path":    {"DIGIKALA_BASE_URL": "https://api.digikala.com/v1"},
		"base query":   {"DIGIKALA_BASE_URL": "https://api.digikala.com?x=1"},
		"proxy scheme": {"DIGIKALA_PROXY_URL": "ftp://x"},
		"proxy bad":    {"DIGIKALA_PROXY_URL": "10.0.0.1:3128"},
	} {
		if _, err := read(env); err == nil {
			t.Errorf("%s: accepted %v", name, env)
		}
	}
}

func TestAISettings(t *testing.T) {
	read := func(extra map[string]string) (Config, error) {
		env := map[string]string{
			"APP_ENV":       "staging",
			"PUBLIC_ORIGIN": "https://shop.example",
			"DATABASE_URL":  "postgres://db/example",
			"OTP_SECRET":    strings.Repeat("x", 32),
			"EXPOSE_OTP":    "true",
		}
		for key, value := range extra {
			env[key] = value
		}
		return Read(func(key string) string { return env[key] }, true)
	}
	cfg, err := read(nil)
	if err != nil || cfg.OpenAIBaseURL != "https://api.openai.com/v1" || cfg.OpenAIModel != "cx/gpt-5.6-luna" ||
		cfg.AIDailyLimit != 500 || cfg.OpenAIAPIKey != "" || cfg.OpenAIProxyURL != "" || cfg.AISpecsEnabled() {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"OPENAI_API_KEY": "test-only-key"})
	if err != nil || !cfg.AISpecsEnabled() {
		t.Fatalf("enabled: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"OPENAI_API_KEY": "test-only-key", "DIGIKALA_ENABLED": "false"})
	if err != nil || cfg.AISpecsEnabled() {
		t.Fatalf("digikala off: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"OPENAI_BASE_URL": "https://dev.xaviro.ir/v1/", "OPENAI_PROXY_URL": "http://10.0.0.1:3128", "AI_DAILY_LIMIT": "20", "OPENAI_MODEL": "m"})
	if err != nil || cfg.OpenAIBaseURL != "https://dev.xaviro.ir/v1" || cfg.OpenAIProxyURL != "http://10.0.0.1:3128" || cfg.AIDailyLimit != 20 || cfg.OpenAIModel != "m" {
		t.Fatalf("custom: %+v, %v", cfg, err)
	}
	for name, env := range map[string]map[string]string{
		"not a url":    {"OPENAI_BASE_URL": "not-a-url"},
		"base scheme":  {"OPENAI_BASE_URL": "ftp://x"},
		"base query":   {"OPENAI_BASE_URL": "https://x/v1?a=1"},
		"proxy scheme": {"OPENAI_PROXY_URL": "ftp://x"},
		"limit zero":   {"AI_DAILY_LIMIT": "0"},
		"limit neg":    {"AI_DAILY_LIMIT": "-1"},
		"limit text":   {"AI_DAILY_LIMIT": "abc"},
	} {
		env["OPENAI_API_KEY"] = "test-only-key"
		_, err := read(env)
		if err == nil {
			t.Errorf("%s: accepted %v", name, env)
		} else if strings.Contains(err.Error(), "test-only-key") {
			t.Errorf("%s: error leaks the key", name)
		}
	}
}
