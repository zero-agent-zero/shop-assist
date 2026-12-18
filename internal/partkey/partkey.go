// Package partkey decides when listings from different shops are the same
// part. A wrong merge is worse than a missed one, so a key exists only when
// the title holds a confident maker model name.
package partkey

import (
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"shop-assist/internal/builder"
)

// noise lists words shops add around the maker model; none names a variant.
var noise = map[string]bool{
	"graphics": true, "graphic": true, "card": true, "gpu": true, "vga": true, "video": true,
	"processor": true, "cpu": true, "motherboard": true, "mainboard": true, "power": true,
	"supply": true, "psu": true, "case": true, "cooler": true, "cooling": true, "memory": true,
	"ram": true, "module": true, "internal": true, "drive": true, "original": true, "genuine": true,
	"black": true, "white": true, "red": true, "blue": true, "silver": true, "gray": true, "grey": true,
	"green": true, "pink": true, "gold": true,
	"orange": true, "yellow": true, "purple": true, "brown": true, "beige": true, "and": true, "with": true, "for": true, "series": true,
	"model": true, "nvidia": true, "geforce": true, "edition": true,
}

// brands maps Persian maker names, as shops write them, to the Latin form.
var brands = []struct{ fa, en string }{
	{"ام اس آی", "msi"}, {"ایسوس", "asus"}, {"گیگابایت", "gigabyte"}, {"گیگا بایت", "gigabyte"}, {"ازراک", "asrock"}, {"بایوستار", "biostar"},
	{"زوتک", "zotac"}, {"پالیت", "palit"}, {"گینوارد", "gainward"}, {"سافایر", "sapphire"}, {"پاورکالر", "powercolor"}, {"پاور کالر", "powercolor"},
	{"ایکس اف ایکس", "xfx"}, {"گالکس", "galax"}, {"اینو تری دی", "inno3d"}, {"پی ان وای", "pny"},
	{"کینگستون", "kingston"}, {"کورسیر", "corsair"}, {"ای دیتا", "adata"}, {"ایکس پی جی", "adata"}, {"جی اسکیل", "gskill"}, {"جیاسکیل", "gskill"},
	{"سامسونگ", "samsung"}, {"وسترن دیجیتال", "westerndigital"}, {"سیگیت", "seagate"}, {"توشیبا", "toshiba"},
	{"کروشیال", "crucial"}, {"کراشیال", "crucial"}, {"گیل", "geil"}, {"لکسار", "lexar"}, {"اپیسر", "apacer"}, {"ادلینک", "addlink"},
	{"هایک سمی", "hiksemi"}, {"هایکسمی", "hiksemi"}, {"هایک ویژن", "hikvision"}, {"پتریوت", "patriot"}, {"پاتریوت", "patriot"},
	{"سیلیکون پاور", "siliconpower"}, {"توین موس", "twinmos"}, {"تویین موس", "twinmos"}, {"کینگ مکس", "kingmax"}, {"کینگ بانک", "kingbank"},
	{"فدک", "fdk"}, {"ایسر", "acer"}, {"ورباتیم", "verbatim"}, {"دیتا پلاس", "dataplus"}, {"اوسکو", "oscoo"}, {"فانشیانگ", "fanxiang"},
	{"ایکس انرژی", "xenergy"}, {"اس کی هاینیکس", "skhynix"}, {"تیم گروپ", "teamgroup"}, {"تی فورس", "teamgroup"}, {"کلو", "klevv"},
	{"نئو فورزا", "neoforza"}, {"داهوا", "dahua"}, {"فیلیپس", "philips"}, {"ویوشیر", "waveshare"},
	{"ای ام دی", "amd"}, {"اینتل", "intel"}, {"انویدیا", "nvidia"}, {"گرین", "green"},
	{"دیپ کول", "deepcool"}, {"کولر مستر", "coolermaster"}, {"کولرمستر", "coolermaster"}, {"ان زد ایکس تی", "nzxt"}, {"ان زی ایکس تی", "nzxt"}, {"ان زد ایکس", "nzxt"}, {"سیسونیک", "seasonic"},
	{"پاورمستر", "powermaster"}, {"فاطر", "fater"}, {"اوست", "awest"}, {"تسکو", "tsco"}, {"گیم دیاس", "gamdias"}, {"گیمینگ دیاس", "gamdias"},
	{"اف اس پی", "fsp"}, {"لیان لی", "lianli"}, {"ترمالتیک", "thermaltake"}, {"اورکول", "evercool"}, {"هایت", "hyte"}, {"مستر تک", "mastertech"},
	{"نوکتوا", "noctua"}, {"آرکتیک", "arctic"}, {"فراکتال", "fractal"},
}

// latinMakers are the makers' names in Latin letters, as titles write them.
var latinMakers = func() []latinMaker {
	names := map[string]string{"westerndigital": `western\s*digital`, "coolermaster": `cooler\s*master`, "gskill": `g\.?\s*skill`,
		"siliconpower": `silicon\s*power`, "teamgroup": `team\s*group|t-?force`, "dataplus": `data\s*plus`, "lianli": `lian\s*li`, "adata": `adata|xpg`,
		"deepcool": `deep\s*cool`, "skhynix": `sk\s*hynix|hynix`, "oscoo": `oscoo?|osc`, "fdk": `fdk(?:\s+series)?`}
	seen := map[string]bool{}
	var out []latinMaker
	for _, b := range brands {
		if seen[b.en] {
			continue
		}
		seen[b.en] = true
		pattern := b.en
		if p := names[b.en]; p != "" {
			pattern = p
		}
		out = append(out, latinMaker{b.en, regexp.MustCompile(`(?i)\b(?:` + pattern + `)\b`)})
	}
	return out
}()

type latinMaker struct {
	en string
	re *regexp.Regexp
}

// makersOf returns every maker the text names, in Persian or Latin. Intel, AMD
// and Nvidia count only alone: a board or card names them beside its maker.
func makersOf(text string) []string {
	s := persianSize.ReplaceAllString(sameLetters.Replace(text), " ")
	s = strings.Join(strings.FieldsFunc(splitScripts(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.'
	}), " ")
	words := " " + s + " "
	var out, chips []string
	add := func(en string) {
		list := &out
		if en == "intel" || en == "amd" || en == "nvidia" {
			list = &chips
		}
		if !slices.Contains(*list, en) {
			*list = append(*list, en)
		}
	}
	for _, b := range brands {
		if strings.Contains(words, " "+b.fa+" ") {
			add(b.en)
		}
	}
	for _, m := range latinMakers {
		// "Green" and "Master" are also plain words; their Persian names are not.
		if m.en != "green" && m.re.MatchString(s) {
			add(m.en)
		}
	}
	if len(out) == 0 {
		return chips
	}
	return out
}

// Key returns "category|brand|model" for a listing, whatever its colour, or ""
// when no confident maker model can be read. The model comes from the English title, else the
// Latin text of the Persian title; brand is a fallback maker, used when the
// titles name none, and may be empty.
func Key(category, brand, titleEn, title string) string {
	if category == "" {
		return ""
	}
	title, sized := persianSizes(title)
	if !sized {
		// A size we cannot read ("چند ترابایت") would leave 1 TB and 2 TB
		// with one key; a missed merge is better.
		return ""
	}
	text := titleEn
	if strings.TrimSpace(text) == "" {
		text = title
	}
	tokens := tokenize(text)
	// The titles name the maker; the brand field can be a search preference
	// (a graphics chip's vendor, say) that differs between shops.
	maker := brandOf("", title+" "+titleEn)
	if maker == "" && len(tokens) > 0 && knownBrand[tokens[0]] {
		maker = tokens[0]
	}
	if maker == "" {
		maker = brandOf(brand, "")
	}
	line := colourIsLine(title, titleEn)
	var model []string
	for _, t := range tokens {
		if t == maker || noise[t] && !(line && colours[t]) {
			continue
		}
		model = append(model, t)
	}
	sort.Strings(model) // word order differs between shops
	joined := strings.Join(model, "")
	if len(model) < 2 || len(joined) < 6 || !hasDigit(joined) {
		return ""
	}
	return category + "|" + maker + "|" + joined + qualifiers(title, titleEn)
}

// qualifiers names what only the words around the model say and makes another
// product: laptop memory, a two-stick kit, a used item.
func qualifiers(title, titleEn string) string {
	text := strings.ToLower(sameLetters.Replace(title + " " + titleEn))
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(text, p) })
	}
	out := ""
	if has("لپ تاپ", "لپتاپ", "sodimm", "so-dimm") {
		out += "+laptop"
	}
	if has("دو کاناله", "دوکاناله", "dual channel") {
		out += "+dual"
	}
	if has("استوک", "open box", "کارکرده", "دست دوم") {
		out += "+used"
	}
	return out
}

// ModelWords returns the Latin words of a title that name its model, without
// the maker, filler words and colours, sorted and without repeats. Unlike Key
// it also answers for a short name such as "Ava"; it only suggests candidates,
// it never says two titles are the same product.
func ModelWords(titleEn, title string) []string {
	out := modelTokens(titleEn, title)
	sort.Strings(out)
	return slices.Compact(out)
}

// modelTokens is ModelWords in the order written, repeats included.
func modelTokens(titleEn, title string) []string {
	title, _ = persianSizes(title)
	text := titleEn
	if strings.TrimSpace(text) == "" {
		text = title
	}
	tokens := tokenize(text)
	maker := brandOf("", title+" "+titleEn)
	if maker == "" && len(tokens) > 0 && knownBrand[tokens[0]] {
		maker = tokens[0]
	}
	var out []string
	for _, t := range tokens {
		if t != maker && !noise[t] {
			out = append(out, t)
		}
	}
	return out
}

// fillers are the words of a Persian title that say nothing of the product.
var fillers = map[string]bool{"کامپیوتر": true, "مدل": true, "گیمینگ": true}

var sameLetters = strings.NewReplacer("ي", "ی", "ك", "ک", "ۀ", "ه", "أ", "ا", "\u200c", " ", "\u200f", " ", "\u200e", " ",
	// "RTX™ 4060": a sign would end the Latin text, and the model with it.
	"™", " ", "®", " ", "©", " ", "\u00a0", " ")

// SameTitle reports whether two shops' listings have the same title, however
// each spells it: case, spacing, punctuation, letter forms, filler words,
// colour and where the model's code is split do not count ("AQ-15TG-B" is "AQ15 TG B").
// That is the same product even when a Key cannot tell.
func SameTitle(titleA, titleB string) bool {
	key := TitleKey(titleA)
	return key != "" && key == TitleKey(titleB)
}

// TitleKey returns what SameTitle compares: the title's Persian words, then
// its Latin text run together in the order written. It is "" when the title
// names no model.
func TitleKey(title string) string {
	s, ok := persianSizes(sameLetters.Replace(title))
	if !ok {
		return ""
	}
	colour := colourWords(title)
	var words, codes []string
	var run []rune
	last := ""
	latin := false
	flush := func() {
		w := string(run)
		run = nil
		if w == "" {
			return
		}
		// "نقره ای", "قهوه ای" and "سرمه ای" are one colour word in two parts.
		suffix := w == "ای" && colour[last] && (last == "نقره" || last == "قهوه" || last == "سرمه")
		last = w
		switch {
		case colour[w] || suffix:
		case latin:
			codes = append(codes, w)
		case !fillers[w]:
			words = append(words, w)
		}
	}
	for _, r := range strings.ToLower(s) {
		isLatin := r < unicode.MaxASCII && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '+'
		if !isLatin && !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		// Shops also write the model right against the maker ("اوستAQ8B").
		if isLatin != latin {
			flush()
			latin = isLatin
		}
		run = append(run, r)
	}
	flush()
	if len(strings.Join(ModelWords("", title), "")) < 3 || (len(words) < 2 && len(codes) < 3) {
		return ""
	}
	return strings.Join(words, " ") + "|" + joinCode(codes)
}

// joinCode runs the parts of a model's code together. Two numbers side by
// side stay apart: "H5 10" is not "H510".
func joinCode(parts []string) string {
	var b strings.Builder
	for _, p := range parts {
		if s := b.String(); s != "" && p != "" && isDigit(s[len(s)-1]) && isDigit(p[0]) {
			b.WriteByte('|')
		}
		b.WriteString(p)
	}
	return b.String()
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// Holds reports whether a title holds all the model words, however it splits
// them: "AQ-15TG-B" holds "aq15", "tg" and "b". Like ModelWords it only
// suggests candidates.
func Holds(titleEn, title string, words []string) bool {
	if len(words) == 0 {
		return false
	}
	have := modelTokens(titleEn, title)
	code := joinCode(have)
	for _, w := range words {
		if !slices.Contains(have, w) && !strings.Contains(code, w) {
			return false
		}
	}
	return true
}

var knownBrand = func() map[string]bool {
	m := map[string]bool{"hp": true, "wd": true, "xpg": true, "pny": true, "evga": true}
	for _, b := range brands {
		m[b.en] = true
	}
	return m
}()

// brandOf returns the normalized maker: the brand field when it is Latin,
// else a Persian name found in the title text.
func brandOf(brand, text string) string {
	if b := strings.Join(tokenize(brand), ""); b != "" {
		return b
	}
	text = persianSize.ReplaceAllString(sameLetters.Replace(text), " ")
	words := " " + strings.Join(strings.FieldsFunc(splitScripts(text), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}), " ") + " "
	for _, b := range brands {
		if strings.Contains(words, " "+b.fa+" ") {
			return b.en
		}
	}
	return ""
}

// persianNumbers are the number words shops write before a size.
var persianNumbers = map[string]string{
	"یک": "1", "دو": "2", "سه": "3", "چهار": "4", "پنج": "5", "شش": "6", "هشت": "8", "ده": "10",
	"دوازده": "12", "شانزده": "16", "بیست و چهار": "24", "سی و دو": "32", "چهل و هشت": "48", "شصت و چهار": "64",
	"صد و بیست و هشت": "128", "دویست و پنجاه و شش": "256", "پانصد و دوازده": "512",
}

var (
	persianDigit = strings.NewReplacer("۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9")
	sizeNumber   = regexp.MustCompile(`([0-9]+(?:\.[0-9]+)?)\s*(گیگابایت|گیگ\s?ابایت|گیگ|ترابایت|ترا)`)
	sizeWord     = func() *regexp.Regexp {
		words := make([]string, 0, len(persianNumbers))
		for w := range persianNumbers {
			words = append(words, regexp.QuoteMeta(w))
		}
		// Longest first, so "سی و دو" wins over "دو".
		sort.Slice(words, func(i, j int) bool { return len(words[i]) > len(words[j]) })
		return regexp.MustCompile(`(^|\s)(` + strings.Join(words, "|") + `)\s+(گیگابایت|گیگ\s?ابایت|گیگ|ترابایت|ترا)`)
	}()
	unreadSize = regexp.MustCompile(`ظرفیت(\s+[^0-9A-Za-z\s]+){1,4}\s*(گیگابایت|گیگ\s?ابایت|ترابایت)`)
)

// persianSizes writes the sizes of a Persian title the Latin way ("دو
// ترابایت" and "۲ ترابایت" become "2TB"), so they are model words. ok is
// false when a size unit is left whose number it could not read.
func persianSizes(title string) (string, bool) {
	s := persianDigit.Replace(title)
	unit := func(u string) string {
		if strings.HasPrefix(u, "ترا") {
			return "TB"
		}
		return "GB"
	}
	s = sizeWord.ReplaceAllStringFunc(s, func(m string) string {
		parts := sizeWord.FindStringSubmatch(m)
		return parts[1] + persianNumbers[parts[2]] + unit(parts[3])
	})
	s = sizeNumber.ReplaceAllStringFunc(s, func(m string) string {
		parts := sizeNumber.FindStringSubmatch(m)
		return parts[1] + unit(parts[2])
	})
	// "گیگابایت" alone is also the maker Gigabyte; only a capacity whose
	// number is left unread ("ظرفیت چندین ترابایت") stops the key.
	if unreadSize.MatchString(s) {
		return s, false
	}
	return s, true
}

// persianSize matches a size written in Persian ("16 گیگابایت", "گیگابایتی"),
// which is a unit, not the maker Gigabyte.
var persianSize = regexp.MustCompile(`[0-9۰-۹]+\s*(گیگ\s?ابایت|ترابایت)\S*|گیگابایتی`)

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

// tokenize lower-cases the Latin alphanumeric runs of s. A number followed by
// a unit token ("16", "GB") becomes one token ("16g"), and "16GB" becomes
// "16g", so size spellings agree.
func tokenize(s string) []string {
	var tokens []string
	var cur strings.Builder
	flush := func() {
		if cur.Len() == 0 {
			return
		}
		tokens = append(tokens, cur.String())
		cur.Reset()
	}
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			cur.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			cur.WriteRune(r + 'a' - 'A')
		default:
			flush()
		}
	}
	flush()
	var out []string
	for _, t := range tokens {
		t = unitShort(t)
		if (t == "g" || t == "t") && len(out) > 0 && allDigits(out[len(out)-1]) {
			out[len(out)-1] += t
			continue
		}
		out = append(out, t)
	}
	return out
}

// unitShort turns "16gb" into "16g" and "gb" into "g".
func unitShort(t string) string {
	for _, unit := range []string{"gb", "tb"} {
		if t == unit {
			return unit[:1]
		}
		if strings.HasSuffix(t, unit) && allDigits(strings.TrimSuffix(t, unit)) {
			return strings.TrimSuffix(t, unit) + unit[:1]
		}
	}
	return t
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// Conflict reports whether two parts' specs disagree on a field that would
// make them different products: a memory type, size, capacity, wattage,
// socket or form factor that both have, with different values.
func Conflict(a, b builder.Specs) bool {
	return len(Differences(a, b)) > 0
}

// Differences lists "field=value" for each shared key field where a and b
// differ, using b's value, in a fixed order.
func Differences(a, b builder.Specs) []string {
	var out []string
	str := func(name, x, y string) {
		if x != "" && y != "" && !strings.EqualFold(x, y) {
			out = append(out, name+"="+strings.ToLower(y))
		}
	}
	num := func(name string, x, y int) {
		if x > 0 && y > 0 && x != y {
			out = append(out, name+"="+itoa(y))
		}
	}
	str("socket", a.Socket, b.Socket)
	str("memory", a.Memory, b.Memory)
	str("form", a.FormFactor, b.FormFactor)
	str("drive", a.DriveType, b.DriveType)
	num("wattage", a.Wattage, b.Wattage)
	num("stick", a.StickGB, b.StickGB)
	num("sticks", a.Sticks, b.Sticks)
	num("capacity", a.CapacityGB, b.CapacityGB)
	return out
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}
