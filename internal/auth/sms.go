package auth

import "context"

type Sender interface {
	SendOTP(ctx context.Context, phone, code string) error
}
