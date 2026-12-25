package appliance

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// Facts is what a title says of an appliance; empty fields are not named.
type Facts struct {
	MakerFa string // as shops write it
	Maker   string // its Latin name
	Model   string // as the title writes it
	Size    float64
	Used    bool
	grade   string // a word like "Plus" that makes another model of a short code
	code    string // the model without spaces, punctuation and maker
}

var letters = strings.NewReplacer("ي", "ی", "ك", "ک", "ۀ", "ه", "أ", "ا", "آ", "ا", "\u200c", " ", "\u200b", " ", "\u200d", "", "\u200e", "", "\u200f", "", "\u00a0", " ", "ـ", "",
	"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
	"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9")

// plain writes a title one way: letter forms, digits and spaces as shops type
// them differ.
func plain(s string) string { return strings.Join(strings.Fields(letters.Replace(s)), " ") }

// leads are words shops put before an appliance's own name.
var leads = map[string]bool{"مینی": true, "دستگاه": true, "هوشمند": true, "ست": true}

var notAppliance = []string{"اسباب بازی", "مناسب برای", "یخچال خودرو", "یخچال صحرایی", "ماکت", "اتو مو", "اتو لوله", "اتو پرس"}

// Is reports whether a title names an appliance of the kind. A filter, stand
// or cover for one starts with its own name.
func (k Kind) Is(title string) bool {
	s := plain(title)
	for _, p := range notAppliance {
		if strings.Contains(s, plain(p)) {
			return false
		}
	}
	for {
		for _, name := range k.names {
			if rest, ok := strings.CutPrefix(s, plain(name)); ok && (rest == "" || !unicode.IsLetter([]rune(rest)[0])) {
				return true
			}
		}
		first, rest, ok := strings.Cut(s, " ")
		if !ok || !leads[first] {
			return false
		}
		s = rest
	}
}

var bareCode = regexp.MustCompile(`[A-Z][A-Za-z0-9\-/]{4,}`)

var latinRun = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9 \-_/.+()]*`)

// Read takes a title apart.
func (k Kind) Read(title string) Facts {
	s := plain(title)
	var f Facts
	spaced := " " + strings.Join(strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ") + " "
	for _, m := range makers {
		if strings.Contains(spaced, " "+plain(m.fa)+" ") {
			f.MakerFa, f.Maker = m.fa, m.en
			break
		}
	}
	if k.size == nil {
		// chosen by sort, not by size
	} else if m := k.size.FindStringSubmatch(s); m != nil {
		f.Size, _ = strconv.ParseFloat(m[1], 64)
		if k.scale != nil {
			f.Size = k.scale(f.Size)
		}
	}
	for _, w := range []string{"استوک", "کارکرده", "دست دوم", "ریفربیش"} {
		f.Used = f.Used || strings.Contains(s, w)
	}
	for _, w := range []string{"پلاس", "پرو", "مکس", "اولترا"} {
		if strings.Contains(spaced, " "+w+" ") {
			f.grade += w
		}
	}
	f.Model = model(s)
	f.code = k.code(f)
	return f
}

// model is the Latin text after the last "مدل" ("model"): the first run with a
// digit, else the first one. "" when the model is written in Persian only.
func model(s string) string {
	at := strings.LastIndex(s, "مدل")
	if at < 0 {
		// "هواپز 6 لیتری تاپسون AF-T1065": the last word that looks like a code.
		code := ""
		for _, run := range bareCode.FindAllString(s, -1) {
			if strings.ContainsAny(run, "0123456789") {
				code = run
			}
		}
		return code
	}
	first := ""
	for _, run := range latinRun.FindAllString(s[at+len("مدل"):], 4) {
		run = strings.TrimRight(strings.TrimSpace(run), "-_/.+(")
		if strings.Count(run, "(") < strings.Count(run, ")") {
			run = strings.TrimSuffix(run, ")")
		}
		if onlyDigits(run) && first != "" {
			continue // a size after the model
		}
		if strings.ContainsAny(run, "0123456789") {
			return run
		}
		if first == "" {
			first = run
		}
	}
	return first
}

func onlyDigits(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

func (k Kind) code(f Facts) string {
	var b strings.Builder
	for _, r := range strings.ToLower(f.Model) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	c := b.String()
	if f.Maker != "" {
		c = strings.TrimPrefix(c, f.Maker)
	}
	// "55U8000F" and "U8000F" with 55 inches beside it are one television.
	if k.Code == "tv" && f.Size > 0 {
		if rest := strings.TrimPrefix(c, strconv.Itoa(int(f.Size))); len(rest) >= 4 {
			c = rest
		}
	}
	return c
}

// colourEnd is the colour makers of white goods end a model code with: white,
// silver or steel after the number (LM-990W, LM-990S). Colour never makes
// another product here, as it does not for computer parts.
var colourEnd = regexp.MustCompile(`^(.*\d)(?:w|s|ss|sb|st|wh)$`)

func (k Kind) uncoloured(code string) string {
	if k.colours {
		if m := colourEnd.FindStringSubmatch(code); m != nil && len(m[1]) >= 4 {
			return m[1]
		}
	}
	return code
}

// Same reports whether two titles surely name one model: the same maker and
// code, and nothing else that disagrees. A missed pair only shows a model
// twice; a wrong one compares prices of different products.
func (k Kind) Same(a, b Facts) bool {
	if a.code == "" || b.code == "" || a.Used != b.Used {
		return false
	}
	if a.Maker != "" && b.Maker != "" && a.Maker != b.Maker {
		return false
	}
	if a.Size > 0 && b.Size > 0 && math.Abs(a.Size-b.Size) > k.slack {
		return false
	}
	if k.uncoloured(a.code) != k.uncoloured(b.code) {
		return false
	}
	// Televisions of one series share the code: only the size tells them apart.
	if k.Code == "tv" && (a.Size == 0 || b.Size == 0) {
		return a.Model != "" && strings.EqualFold(a.Model, b.Model) && strings.ContainsAny(a.code[:1], "0123456789")
	}
	if len(a.code) < 6 && a.grade != b.grade {
		return false
	}
	knownMaker := a.Maker != "" && b.Maker != ""
	switch {
	case knownMaker && len(a.code) >= 4:
		return true
	case knownMaker: // "Q9 W": short, so the size must agree as well
		return a.Size > 0 && b.Size > 0
	default:
		return len(a.code) >= 6 && strings.ContainsAny(a.code, "0123456789") && strings.ContainsAny(a.code, "abcdefghijklmnopqrstuvwxyz")
	}
}
