package specread

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"shop-assist/internal/builder"
)

// Parse reads the model's reply. It takes the first JSON object in the reply,
// ignoring surrounding prose or code fences, and keeps only the category's
// fields with values builder.KnownSpecs accepts. A missing matchesCategory
// counts as true. ErrUnavailable means the reply holds no JSON object.
func Parse(category builder.Category, reply string) (Result, error) {
	obj, ok := firstObject(reply)
	if !ok {
		return Result{}, ErrUnavailable
	}
	matches := true
	if raw, ok := obj["matchesCategory"]; ok {
		var b bool
		if json.Unmarshal(raw, &b) == nil {
			matches = b
		}
	}
	if !matches {
		return Result{MatchesCategory: false}, nil
	}
	fields := builder.CategoryFields(category)
	var specs builder.Specs
	for _, field := range fields {
		raw, ok := obj[field]
		if !ok {
			continue
		}
		switch field {
		case "socket":
			specs.Socket = readString(raw)
		case "memory":
			specs.Memory = readString(raw)
		case "formFactor":
			specs.FormFactor = readString(raw)
		case "formFactors":
			specs.FormFactors = readList(raw)
		case "sockets":
			specs.Sockets = readList(raw)
		case "powerWatts":
			specs.PowerWatts = readWatts(raw)
		case "wattage":
			specs.Wattage = readWatts(raw)
		}
	}
	specs = builder.KnownSpecs(category, specs)
	return Result{Specs: specs, AIFields: builder.PresentFields(specs), MatchesCategory: true}, nil
}

// firstObject decodes one JSON value from each '{' in turn and returns the
// first that is an object; trailing text after it is ignored.
func firstObject(reply string) (map[string]json.RawMessage, bool) {
	for i := strings.IndexByte(reply, '{'); i >= 0; {
		var obj map[string]json.RawMessage
		dec := json.NewDecoder(strings.NewReader(reply[i:]))
		if dec.Decode(&obj) == nil && obj != nil {
			return obj, true
		}
		next := strings.IndexByte(reply[i+1:], '{')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return nil, false
}

// readString accepts a string, or the first string of a list.
func readString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	if list := readList(raw); len(list) > 0 {
		return list[0]
	}
	return ""
}

// readList accepts a list of strings or a single string.
func readList(raw json.RawMessage) []string {
	var items []any
	if json.Unmarshal(raw, &items) == nil {
		var out []string
		for _, item := range items {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []string{s}
	}
	return nil
}

// readWatts accepts a JSON number, or a string whose first digit run (after
// mapping Persian and Arabic digits to Latin) is the value.
func readWatts(raw json.RawMessage) int {
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		if f < 0 || f > math.MaxInt32 {
			return 0
		}
		return int(math.Round(f))
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return 0
	}
	digits := []rune(latinDigits(s))
	start := slices.IndexFunc(digits, isLatinDigit)
	if start < 0 {
		return 0
	}
	end := start
	for end < len(digits) && isLatinDigit(digits[end]) {
		end++
	}
	n, err := strconv.Atoi(string(digits[start:end]))
	if err != nil {
		return 0
	}
	return n
}

func isLatinDigit(r rune) bool { return r >= '0' && r <= '9' }

func latinDigits(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= '۰' && r <= '۹':
			return '0' + r - '۰'
		case r >= '٠' && r <= '٩':
			return '0' + r - '٠'
		}
		return r
	}, s)
}
