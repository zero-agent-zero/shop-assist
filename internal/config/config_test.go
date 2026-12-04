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
