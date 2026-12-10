package specparse

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"shop-assist/internal/builder"
)

// Digits converts Persian and Arabic digits and removes thousands separators.
func Digits(s string) string {
	return string(withoutThousands([]rune(latinDigits(s))))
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

// FirstInteger reads the first digit run in legacy AI replies.
func FirstInteger(s string) (int, bool) {
	digits := []rune(Digits(s))
	start := slices.IndexFunc(digits, isLatinDigit)
	if start < 0 {
		return 0, false
	}
	end := start
	for end < len(digits) && isLatinDigit(digits[end]) {
		end++
	}
	n, err := strconv.Atoi(string(digits[start:end]))
	if err != nil {
		return 0, false
	}
	return n, true
}

var (
	socketPrefix        = regexp.MustCompile(`\b(LGA|AM|FM|TR|STRX|SWRX|STR|SP)[ \t]+([0-9])`)
	socketToken         = regexp.MustCompile(`[A-Z0-9_+\-]+`)
	socketID            = regexp.MustCompile(`^(?:LGA|AM|FM|TR|STRX|SWRX|STR|SP)[0-9]+(?:-[0-9]+|\+)?$`)
	bareSocketID        = regexp.MustCompile(`^[0-9]+(?:-[0-9]+)?$`)
	memoryType          = regexp.MustCompile(`\b(?:LP)?DDR[ \t-]*[0-9]+[A-Z]*\b`)
	memoryAlternate     = regexp.MustCompile(`(?:[/,،&|+-]|\bor\b|\band\b|یا|و)\s*[0-9]\b`)
	socketAlternate     = regexp.MustCompile(`(?:[/,،&|]|\bor\b|\band\b|یا|و)\s*[0-9]+\b`)
	formFactorSeparator = regexp.MustCompile(`[,،/|;؛\r\n&]+|\s+(?:and|و)\s+`)
)

func sockets(s string) []string {
	s = socketPrefix.ReplaceAllString(strings.ToUpper(latinDigits(s)), "${1}${2}")
	var out []string
	var previous string
	var end int
	for _, span := range socketToken.FindAllStringIndex(s, -1) {
		token := s[span[0]:span[1]]
		if strings.HasPrefix(previous, "LGA") && strings.TrimSpace(s[end:span[0]]) == "/" && bareSocketID.MatchString(token) {
			token = "LGA" + token
		}
		if socketID.MatchString(token) && !slices.Contains(out, token) {
			out = append(out, token)
		}
		previous, end = token, span[1]
	}
	return out
}

func oneSocket(s string) string {
	if socketAlternate.MatchString(strings.ToLower(latinDigits(s))) {
		return ""
	}
	return single(sockets(s))
}

func single(values []string) string {
	if len(values) == 1 {
		return values[0]
	}
	return ""
}

func memory(s string) string {
	s = strings.ToUpper(latinDigits(s))
	if memoryAlternate.MatchString(strings.ToLower(s)) {
		return ""
	}
	var out []string
	for _, value := range memoryType.FindAllString(s, -1) {
		value = strings.NewReplacer(" ", "", "\t", "", "-", "").Replace(value)
		if !slices.Contains(out, value) {
			out = append(out, value)
		}
	}
	return single(out)
}

// Strict readers accept a single quantity. The existing AI reply reader
// still accepts the first digit run in a longer string.
var (
	quantity      = `[0-9]+(?:(?:[.,٬، ]\x20*)[0-9]{3})*`
	wattValue     = regexp.MustCompile(`^(?:(?:up to|تا)\s+)?(` + quantity + `)\s*(?:وات|watts?|w)$`)
	countValue    = regexp.MustCompile(`^([0-9]+|صفر|یک|دو|سه|چهار|پنج|شش|هفت|هشت|نه|ده)(?:\s+(?:عدد|modules?|sticks?|slots?))?$`)
	capacityValue = regexp.MustCompile(`^(` + quantity + `(?:[.٫][0-9]+)?|یک|دو|سه|چهار|پنج|شش|هفت|هشت|نه|ده)\s*(ترابایت|tb|گیگابایت|gb)$`)
	nvmeValue     = regexp.MustCompile(`\bnvme\b`)
	sataValue     = regexp.MustCompile(`\bsata\b`)
	ssdValue      = regexp.MustCompile(`\bssd\b`)
	hddValue      = regexp.MustCompile(`\b(?:hdd|hard disk|hard drive)\b`)
	gpuName       = regexp.MustCompile(`\b(?:radeon|intel iris|iris xe|intel uhd|uhd graphics|vega|intel arc|intel hd|hd graphics)\b`)
	gpuQualifier  = regexp.MustCompile(`\b(?:no|not|none|without|discrete|dedicated|required|optional)\b|فاقد|ندارد|بدون`)
)

var numberWords = map[string]int{
	"یک": 1, "دو": 2, "سه": 3, "چهار": 4, "پنج": 5,
	"شش": 6, "هفت": 7, "هشت": 8, "نه": 9, "ده": 10,
}

func integer(s string) int {
	if n := numberWords[s]; n > 0 {
		return n
	}
	n, err := strconv.Atoi(Digits(s))
	if err != nil {
		return 0
	}
	return n
}

func Watts(s string) (int, bool) {
	match := wattValue.FindStringSubmatch(strings.ToLower(strings.TrimSpace(latinDigits(s))))
	if match == nil {
		return 0, false
	}
	n := integer(match[1])
	return n, n > 0
}

func count(s string) int {
	if match := countValue.FindStringSubmatch(latinDigits(s)); match != nil {
		return integer(match[1])
	}
	return 0
}

func capacityGB(s string) int {
	match := capacityValue.FindStringSubmatch(latinDigits(s))
	if match == nil {
		return 0
	}
	value := match[1]
	n := float64(numberWords[value])
	if n == 0 {
		var err error
		n, err = strconv.ParseFloat(strings.ReplaceAll(Digits(value), "٫", "."), 64)
		if err != nil {
			return 0
		}
	}
	if match[2] == "ترابایت" || match[2] == "tb" {
		n *= 1000
	}
	if n > math.MaxInt32 || math.Trunc(n) != n {
		return 0
	}
	return int(n)
}

func driveType(title, value string, spinning bool) string {
	nvme := nvmeValue.MatchString(value)
	sata := sataValue.MatchString(value)
	hdd := hddValue.MatchString(value) || strings.Contains(value, "هارد")
	ssd := ssdValue.MatchString(value) || ssdValue.MatchString(title) || strings.Contains(value, "اس اس دی")
	switch {
	case nvme && !sata && !hdd && !spinning:
		return "NVME"
	case !nvme && !ssd && (hdd || (sata && spinning)):
		return "HDD"
	case sata && ssd && !nvme && !hdd && !spinning:
		return "SATA"
	default:
		return ""
	}
}

func integratedGraphics(s string) *bool {
	switch s {
	case "ندارد", "خیر", "فاقد پردازنده گرافیکی مجتمع", "فاقد خروجی گرافیک",
		"بدون پردازنده گرافیکی", "بدون پردازنده گرافیکی (graphics)",
		"none", "no", "not supported", "no integrated graphics", "no graphics", "graphics: none":
		no := false
		return &no
	case "دارد", "بله", "دارای پردازنده گرافیکی مجتمع", "yes":
		yes := true
		return &yes
	}
	// In English, generic mentions of graphics can describe a requirement for
	// a separate card. Require a recognizable GPU family for a named iGPU.
	if gpuName.MatchString(s) && !gpuQualifier.MatchString(s) {
		yes := true
		return &yes
	}
	return nil
}

func formFactors(value string) []string {
	return builder.KnownSpecs(builder.Case, builder.Specs{FormFactors: formFactorSeparator.Split(value, -1)}).FormFactors
}
