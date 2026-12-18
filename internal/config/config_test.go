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

func TestShopSettings(t *testing.T) {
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
	if err != nil || len(cfg.Shops) != 1 || cfg.Shops[0] != (Shop{Code: "digikala"}) {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"SHOPS": "digikala, technolife", "SHOP_DIGIKALA_BASE_URL": "http://127.0.0.1:9000/", "SHOP_DIGIKALA_PROXY_URL": "http://10.0.0.1:3128"})
	if err != nil || len(cfg.Shops) != 2 || cfg.Shops[0] != (Shop{Code: "digikala", BaseURL: "http://127.0.0.1:9000", ProxyURL: "http://10.0.0.1:3128"}) || cfg.Shops[1].Code != "technolife" {
		t.Fatalf("custom: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"SHOP_DIGIKALA_PROXY_URL": "http://user:pa%40ss@10.0.0.1:3128"})
	if err != nil || cfg.Shops[0].ProxyURL != "http://user:pa%40ss@10.0.0.1:3128" {
		t.Fatalf("authenticated proxy rejected: %v", err)
	}
	for name, env := range map[string]map[string]string{
		"bad code":     {"SHOPS": "Digikala"},
		"duplicate":    {"SHOPS": "digikala,digikala"},
		"not a url":    {"SHOP_DIGIKALA_BASE_URL": "not-a-url"},
		"base path":    {"SHOP_DIGIKALA_BASE_URL": "https://api.digikala.com/v1"},
		"base query":   {"SHOP_DIGIKALA_BASE_URL": "https://api.digikala.com?x=1"},
		"proxy scheme": {"SHOP_DIGIKALA_PROXY_URL": "ftp://x"},
		"proxy bad":    {"SHOP_DIGIKALA_PROXY_URL": "10.0.0.1:3128"},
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
		cfg.AIDailyLimit != 500 || cfg.InterviewBuildsPerHour != 3 || cfg.OpenAIAPIKey != "" || cfg.OpenAIProxyURL != "" || cfg.AISpecsEnabled() {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	if len(cfg.OpenAIFallbackModels) != 0 {
		t.Fatalf("default fallbacks: %v", cfg.OpenAIFallbackModels)
	}
	cfg, err = read(map[string]string{"OPENAI_FALLBACK_MODELS": " cx/gpt-6-luna , ,cx/gpt-5.6-luna[1m] "})
	if err != nil || strings.Join(cfg.OpenAIFallbackModels, "|") != "cx/gpt-6-luna|cx/gpt-5.6-luna[1m]" {
		t.Fatalf("fallbacks: %v, %v", cfg.OpenAIFallbackModels, err)
	}
	cfg, err = read(map[string]string{"OPENAI_API_KEY": "test-only-key"})
	if err != nil || !cfg.AISpecsEnabled() {
		t.Fatalf("enabled: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"OPENAI_API_KEY": "test-only-key", "SHOPS": " "})
	if err != nil || !cfg.AISpecsEnabled() {
		t.Fatalf("default shop: %+v, %v", cfg, err)
	}
	cfg, err = read(map[string]string{"OPENAI_BASE_URL": "https://dev.xaviro.ir/v1/", "OPENAI_PROXY_URL": "http://10.0.0.1:3128", "AI_DAILY_LIMIT": "20", "INTERVIEW_BUILDS_PER_HOUR": "10", "OPENAI_MODEL": "m"})
	if err != nil || cfg.OpenAIBaseURL != "https://dev.xaviro.ir/v1" || cfg.OpenAIProxyURL != "http://10.0.0.1:3128" || cfg.AIDailyLimit != 20 || cfg.InterviewBuildsPerHour != 10 || cfg.OpenAIModel != "m" {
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
		"builds zero":  {"INTERVIEW_BUILDS_PER_HOUR": "0"},
		"builds text":  {"INTERVIEW_BUILDS_PER_HOUR": "abc"},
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

func specSourceEnv(extra map[string]string) (Config, error) {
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

func TestSpecSourceHostsOnlyInStaging(t *testing.T) {
	cfg, err := specSourceEnv(map[string]string{"SPEC_SOURCE_HOSTS": "a.test, b.test"})
	if err != nil || len(cfg.SpecSourceHosts) != 2 || cfg.SpecSourceHosts[1] != "b.test" {
		t.Fatalf("staging: %+v, %v", cfg, err)
	}
	cfg, err = specSourceEnv(nil)
	if err != nil || cfg.SpecSourceHosts != nil || cfg.SpecSourcesProxyURL != "" {
		t.Fatalf("defaults: %+v, %v", cfg, err)
	}
	_, err = specSourceEnv(map[string]string{"APP_ENV": "production", "EXPOSE_OTP": "false", "SPEC_SOURCE_HOSTS": "a.test"})
	if err == nil || err.Error() != "SPEC_SOURCE_HOSTS is only allowed in staging" {
		t.Fatalf("production: %v", err)
	}
	for _, bad := range []string{"https://a.test", "a.test:8080", "http://a.test/x", "a.test/x", "http://a.test:80", " , ,"} {
		if _, err := specSourceEnv(map[string]string{"SPEC_SOURCE_HOSTS": bad}); err == nil {
			t.Errorf("hosts accepted %q", bad)
		}
	}
	if _, err := specSourceEnv(map[string]string{"SPEC_SOURCES_PROXY_URL": "10.0.0.1:3128"}); err == nil {
		t.Fatal("accepted a bad proxy")
	}
	if cfg, err := specSourceEnv(map[string]string{"SPEC_SOURCES_PROXY_URL": "http://u:p@10.0.0.1:3128"}); err != nil || cfg.SpecSourcesProxyURL == "" {
		t.Fatalf("proxy: %+v, %v", cfg, err)
	}
}

func TestWikipediaBaseURLRules(t *testing.T) {
	cfg, err := specSourceEnv(nil)
	if err != nil || cfg.WikipediaBaseURL != "https://en.wikipedia.org" {
		t.Fatalf("default: %+v, %v", cfg, err)
	}
	cfg, err = specSourceEnv(map[string]string{"WIKIPEDIA_BASE_URL": "HTTP://127.0.0.1:9000/"})
	if err != nil || cfg.WikipediaBaseURL != "http://127.0.0.1:9000" || !cfg.WikipediaHTTP {
		t.Fatalf("staging http: %+v, %v", cfg, err)
	}
	prod := map[string]string{"APP_ENV": "production", "EXPOSE_OTP": "false"}
	prod["WIKIPEDIA_BASE_URL"] = "http://wiki.example"
	if _, err := specSourceEnv(prod); err == nil {
		t.Fatal("production accepted http Wikipedia")
	}
	for _, bad := range []string{"not-a-url", "https://en.wikipedia.org/wiki", "https://en.wikipedia.org?x=1", "ftp://x"} {
		if _, err := specSourceEnv(map[string]string{"WIKIPEDIA_BASE_URL": bad}); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestMelipayamakSettings(t *testing.T) {
	read := func(extra map[string]string) (Config, error) {
		env := map[string]string{
			"APP_ENV":       "production",
			"PUBLIC_ORIGIN": "https://shop.example",
			"DATABASE_URL":  "postgres://db/example",
			"OTP_SECRET":    strings.Repeat("x", 32),
		}
		for key, value := range extra {
			env[key] = value
		}
		return Read(func(key string) string { return env[key] }, false)
	}
	full := map[string]string{"MELIPAYAMAK_USERNAME": "user", "MELIPAYAMAK_PASSWORD": "key", "MELIPAYAMAK_BODY_ID": "12345"}
	cfg, err := read(full)
	if err != nil || !cfg.Melipayamak.Enabled() || cfg.Melipayamak.BodyID != 12345 {
		t.Fatalf("configured SMS: %+v, %v", cfg.Melipayamak, err)
	}
	if _, err := read(nil); err == nil {
		t.Fatal("production started without SMS")
	}
	for name, extra := range map[string]map[string]string{
		"missing password": {"MELIPAYAMAK_USERNAME": "user", "MELIPAYAMAK_BODY_ID": "1"},
		"bad body id":      {"MELIPAYAMAK_USERNAME": "user", "MELIPAYAMAK_PASSWORD": "key", "MELIPAYAMAK_BODY_ID": "x"},
		"http in prod":     {"MELIPAYAMAK_USERNAME": "user", "MELIPAYAMAK_PASSWORD": "key", "MELIPAYAMAK_BODY_ID": "1", "MELIPAYAMAK_BASE_URL": "http://sms.example"},
		"base url alone":   {"MELIPAYAMAK_BASE_URL": "https://sms.example"},
	} {
		if _, err := read(extra); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
