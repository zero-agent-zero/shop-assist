package auth

import (
	"errors"
	"strings"
	"unicode"
)

var ErrInvalidPhone = errors.New("invalid Iranian mobile number")

func NormalizePhone(input string) (string, error) {
	var number strings.Builder
	for _, r := range input {
		switch {
		case r >= '0' && r <= '9':
			number.WriteRune(r)
		case r >= '۰' && r <= '۹':
			number.WriteRune('0' + r - '۰')
		case r >= '٠' && r <= '٩':
			number.WriteRune('0' + r - '٠')
		case r == '+' && number.Len() == 0:
			number.WriteRune(r)
		case unicode.IsSpace(r) || r == '-' || r == '(' || r == ')':
		default:
			return "", ErrInvalidPhone
		}
	}
	digits := number.String()
	switch {
	case strings.HasPrefix(digits, "+98"):
		digits = digits[3:]
	case strings.HasPrefix(digits, "0098"):
		digits = digits[4:]
	case len(digits) == 12 && strings.HasPrefix(digits, "98"):
		digits = digits[2:]
	case strings.HasPrefix(digits, "0"):
		digits = digits[1:]
	}
	if len(digits) != 10 || digits[0] != '9' {
		return "", ErrInvalidPhone
	}
	return "+98" + digits, nil
}
