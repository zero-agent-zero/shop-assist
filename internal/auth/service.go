package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"time"
)

var (
	ErrInvalidCode     = errors.New("invalid or expired verification code")
	ErrLimited         = errors.New("try again later")
	ErrUnauthenticated = errors.New("authentication required")
	ErrDelivery        = errors.New("SMS delivery unavailable")
)

const SessionTTL = 30 * 24 * time.Hour

type Account struct {
	ID    int64  `json:"-"`
	Phone string `json:"phone"`
}

type Challenge struct {
	Phone     string
	Digest    []byte
	CreatedAt time.Time
	ExpiresAt time.Time
}

type Store interface {
	SaveChallenge(context.Context, Challenge, string) error
	DiscardChallenge(context.Context, Challenge) error
	ConsumeChallenge(context.Context, string, string, []byte, []byte, time.Time, time.Time) error
	SessionAccount(context.Context, []byte, time.Time) (Account, error)
	DeleteSession(context.Context, []byte) error
}

type Service struct {
	store     Store
	secret    []byte
	sender    Sender
	exposeOTP bool
	Now       func() time.Time
}

func New(store Store, secret string, sender Sender, exposeOTP bool) (*Service, error) {
	if len(secret) < 32 {
		return nil, errors.New("OTP secret must contain at least 32 bytes")
	}
	if sender == nil && !exposeOTP {
		return nil, ErrDelivery
	}
	return &Service{store: store, secret: []byte(secret), sender: sender, exposeOTP: exposeOTP, Now: time.Now}, nil
}

func (s *Service) Request(ctx context.Context, rawPhone, client string) (string, error) {
	phone, err := NormalizePhone(rawPhone)
	if err != nil {
		return "", err
	}
	number, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	code := fmt.Sprintf("%06d", number.Int64())
	now := s.Now()
	challenge := Challenge{Phone: phone, Digest: s.digest(phone, code), CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	if err := s.store.SaveChallenge(ctx, challenge, client); err != nil {
		return "", err
	}
	if s.sender != nil {
		if err := s.sender.SendOTP(ctx, phone, code); err != nil {
			cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			_ = s.store.DiscardChallenge(cleanup, challenge)
			return "", ErrDelivery
		}
	}
	if s.exposeOTP {
		return code, nil
	}
	return "", nil
}

var codePattern = regexp.MustCompile(`^[0-9]{6}$`)

func (s *Service) Verify(ctx context.Context, rawPhone, code, client string) (string, error) {
	phone, err := NormalizePhone(rawPhone)
	if err != nil || !codePattern.MatchString(code) {
		return "", ErrInvalidCode
	}
	token := base64.RawURLEncoding.EncodeToString(makeToken())
	digest := sha256.Sum256([]byte(token))
	now := s.Now()
	if err := s.store.ConsumeChallenge(ctx, phone, client, s.digest(phone, code), digest[:], now, now.Add(SessionTTL)); err != nil {
		return "", err
	}
	return token, nil
}

func makeToken() []byte {
	token := make([]byte, 32)
	rand.Read(token)
	return token
}

func (s *Service) digest(phone, code string) []byte {
	mac := hmac.New(sha256.New, s.secret)
	mac.Write([]byte(phone))
	mac.Write([]byte{0})
	mac.Write([]byte(code))
	return mac.Sum(nil)
}

func (s *Service) Account(ctx context.Context, token string) (Account, error) {
	if len(token) != 43 {
		return Account{}, ErrUnauthenticated
	}
	digest := sha256.Sum256([]byte(token))
	return s.store.SessionAccount(ctx, digest[:], s.Now())
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if len(token) != 43 {
		return nil
	}
	digest := sha256.Sum256([]byte(token))
	return s.store.DeleteSession(ctx, digest[:])
}
