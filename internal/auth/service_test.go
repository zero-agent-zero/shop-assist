package auth_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"shop-assist/internal/auth"
	"shop-assist/internal/testdb"
)

func TestIranianMobileNormalization(t *testing.T) {
	for _, raw := range []string{"09121234567", "+98 912-123-4567", "۰۹۱۲۱۲۳۴۵۶۷", "٠٩١٢١٢٣٤٥٦٧", "00989121234567"} {
		if got, err := auth.NormalizePhone(raw); err != nil || got != "+989121234567" {
			t.Errorf("%q => %q (%v)", raw, got, err)
		}
	}
	for _, raw := range []string{"02112345678", "+12025550129", "0912123456", "0912ABC4567", "++989121234567"} {
		if _, err := auth.NormalizePhone(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestOTPChallengeLifecycle(t *testing.T) {
	ctx := context.Background()
	db := testdb.Open(t)
	now := time.Now().UTC().Truncate(time.Second)
	service, err := auth.New(db, strings.Repeat("x", 32), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	service.Now = func() time.Time { return now }
	request := func() string {
		t.Helper()
		code, err := service.Request(ctx, "09121234567", "127.0.0.1")
		if err != nil || len(code) != 6 {
			t.Fatalf("request: %v, length %d", err, len(code))
		}
		return code
	}
	code := request()
	if _, err := service.Request(ctx, "۰۹۱۲۱۲۳۴۵۶۷", "127.0.0.2"); !errors.Is(err, auth.ErrLimited) {
		t.Fatalf("cooldown: %v", err)
	}
	now = now.Add(5 * time.Minute)
	if _, err := service.Verify(ctx, "09121234567", code, "127.0.0.1"); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("expired code: %v", err)
	}
	code = request()
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for range 5 {
		if _, err := service.Verify(ctx, "09121234567", wrong, "127.0.0.1"); !errors.Is(err, auth.ErrInvalidCode) {
			t.Fatalf("wrong code: %v", err)
		}
	}
	if _, err := service.Verify(ctx, "09121234567", code, "127.0.0.1"); !errors.Is(err, auth.ErrInvalidCode) {
		t.Fatalf("attempt limit: %v", err)
	}
	now = now.Add(time.Minute)
	code = request()
	var success atomic.Int32
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			token, err := service.Verify(ctx, "09121234567", code, "127.0.0.1")
			if err == nil {
				success.Add(1)
				account, tokenErr := service.Account(ctx, token)
				if tokenErr != nil || account.Phone != "+989121234567" {
					t.Errorf("session: %+v %v", account, tokenErr)
				}
				if logoutErr := service.Logout(ctx, token); logoutErr != nil {
					t.Error(logoutErr)
				}
				if _, tokenErr := service.Account(ctx, token); !errors.Is(tokenErr, auth.ErrUnauthenticated) {
					t.Errorf("revoked session: %v", tokenErr)
				}
			} else if !errors.Is(err, auth.ErrInvalidCode) {
				t.Errorf("verify: %v", err)
			}
		})
	}
	wg.Wait()
	if success.Load() != 1 {
		t.Fatalf("successful verifications = %d", success.Load())
	}
}

func TestPerClientOTPRequestLimitAcrossNumbers(t *testing.T) {
	ctx := context.Background()
	service, err := auth.New(testdb.Open(t), strings.Repeat("x", 32), nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, prefix := range "0123456789" {
		for _, suffix := range "12" {
			phone := "091212345" + string(prefix) + string(suffix)
			if _, err := service.Request(ctx, phone, "192.0.2.1"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := service.Request(ctx, "09121234600", "192.0.2.1"); !errors.Is(err, auth.ErrLimited) {
		t.Fatalf("client limit: %v", err)
	}
	if _, err := service.Request(ctx, "09121234600", "192.0.2.2"); err != nil {
		t.Fatalf("different client blocked: %v", err)
	}
}
