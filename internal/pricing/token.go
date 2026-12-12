package pricing

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"

	"shop-assist/internal/builder"
)

// ErrInvalidQuote means a quote token is malformed, forged or from another key.
var ErrInvalidQuote = errors.New("invalid quote")

const maxTokenLen = 4096

// Signer signs offers so a client cannot forge a shop price.
type Signer struct{ key []byte }

// NewSigner derives the signing key from the OTP secret.
func NewSigner(otpSecret string) Signer {
	mac := hmac.New(sha256.New, []byte(otpSecret))
	mac.Write([]byte("shop-offer-v1"))
	return Signer{key: mac.Sum(nil)}
}

func (s Signer) mac(payload string) []byte {
	mac := hmac.New(sha256.New, s.key)
	mac.Write([]byte(payload))
	return mac.Sum(nil)
}

// Sign returns base64url(json(offer)), which carries shop, listing id, price and times, + "." + base64url(hmac).
func (s Signer) Sign(q builder.Offer) string {
	q.FetchedAt = q.FetchedAt.UTC()
	q.CheckedAt = q.CheckedAt.UTC()
	raw, _ := json.Marshal(q) // plain struct of basic types: cannot fail
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return payload + "." + base64.RawURLEncoding.EncodeToString(s.mac(payload))
}

// Verify checks the signature and returns the signed offer.
func (s Signer) Verify(token string) (builder.Offer, error) {
	var q builder.Offer
	if len(token) == 0 || len(token) > maxTokenLen {
		return q, ErrInvalidQuote
	}
	parts := strings.Split(token, ".")
	if len(parts) != 2 {
		return q, ErrInvalidQuote
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil || !hmac.Equal(sig, s.mac(parts[0])) {
		return q, ErrInvalidQuote
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil || json.Unmarshal(raw, &q) != nil {
		return builder.Offer{}, ErrInvalidQuote
	}
	return q, nil
}
