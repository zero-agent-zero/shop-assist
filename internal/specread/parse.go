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
// counts as true; it may also be the string "true" or "false" in any case.
// Watts below sane floors are dropped. ErrUnavailable means the reply holds
// no JSON object.
func Parse(category builder.Category, reply string) (Result, error) {
	obj, ok := FirstObject(reply)
	if !ok {
		return Result{}, ErrUnavailable
	}
	matches := true
	if raw, ok := obj["matchesCategory"]; ok {
		var b bool
		var str string
		switch {
		case json.Unmarshal(raw, &b) == nil:
			matches = b
		case json.Unmarshal(raw, &str) == nil && strings.EqualFold(strings.TrimSpace(str), "false"):
			matches = false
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
			specs.PowerWatts = atLeast(readWatts(raw), minPowerWatts)
		case "wattage":
			specs.Wattage = atLeast(readWatts(raw), minWattage)
		case "stickGB":
			specs.StickGB = readWatts(raw)
		case "sticks":
			specs.Sticks = readWatts(raw)
		case "memorySlots":
			specs.MemorySlots = readWatts(raw)
		case "m2Slots":
			specs.M2Slots = readWatts(raw)
		case "driveType":
			specs.DriveType = readString(raw)
		case "capacityGB":
			specs.CapacityGB = readWatts(raw)
		}
	}
	if category == builder.CPU {
		specs.IntegratedGraphics = readBool(obj["integratedGraphics"])
	}
	specs = builder.KnownSpecs(category, specs)
	return Result{Specs: specs, AIFields: builder.PresentFields(specs), MatchesCategory: true}, nil
}

// Floors for AI-read watts: smaller values are misreads (a thousands
// separator taken as a decimal point, a unit mix-up) and are dropped.
const (
	minWattage    = 100 // power supply
	minPowerWatts = 5   // CPU or graphics card draw
)

func atLeast(n, floor int) int {
	if n < floor {
		return 0
	}
	return n
}

// FirstObject decodes one JSON value from each '{' in turn and returns the
// first that is an object; trailing text after it is ignored.
func FirstObject(reply string) (map[string]json.RawMessage, bool) {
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

// readWatts (used for every whole-number field) accepts a JSON number, or a string whose first digit run (after
// mapping Persian and Arabic digits to Latin and dropping thousands
// separators) is the value.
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
	digits := withoutThousands([]rune(latinDigits(s)))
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

// withoutThousands drops thousands separators between digits: ',', '٬'
// (U+066C) and '،' always, '.' and ' ' only when exactly three digits follow,
// so "1,200", "۱٬۲۰۰" and "1.200" read as 1200 but "3.8" stays a decimal.
func withoutThousands(rs []rune) []rune {
	out := make([]rune, 0, len(rs))
	for i, r := range rs {
		if i > 0 && i+1 < len(rs) && isLatinDigit(rs[i-1]) && isLatinDigit(rs[i+1]) {
			switch r {
			case ',', '٬', '،':
				continue
			case '.', ' ':
				if threeDigitsFollow(rs, i) {
					continue
				}
			}
		}
		out = append(out, r)
	}
	return out
}

func threeDigitsFollow(rs []rune, i int) bool {
	n := 0
	for j := i + 1; j < len(rs) && isLatinDigit(rs[j]); j++ {
		n++
	}
	return n == 3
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

// readBool reads true or false, also as a string in any case; else nil.
func readBool(raw json.RawMessage) *bool {
	var b bool
	var str string
	switch {
	case raw == nil || strings.TrimSpace(string(raw)) == "null":
		return nil
	case json.Unmarshal(raw, &b) == nil:
		return &b
	case json.Unmarshal(raw, &str) == nil:
		switch strings.ToLower(strings.TrimSpace(str)) {
		case "true":
			b = true
			return &b
		case "false":
			return &b
		}
	}
	return nil
}
