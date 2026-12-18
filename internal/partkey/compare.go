package partkey

import (
	"regexp"
	"slices"
	"strings"
	"unicode"

	"shop-assist/internal/builder"
)

// Likeness is what two titles alone say about two listings.
type Likeness int

const (
	// Different: the titles name different products, or share too little to be
	// worth asking a model about.
	Different Likeness = iota
	// Unsure: the models agree as far as both titles tell, but one says more.
	Unsure
	// Same: the same maker and model, and nothing in the titles disagrees.
	Same
)

// Compare reads what each title says (the maker, the model's code and the
// attributes that make another product) and compares those, so the words a
// shop adds around them, their order and where a code is split do not count.
func Compare(category builder.Category, a, b Title) Likeness {
	return read(category, a).compare(category, read(category, b))
}

// Title is a listing's two titles; En may be empty.
type Title struct{ Fa, En string }

// facts is what a title says of a product. An attribute the title does not
// name is "".
type facts struct {
	makers []string
	code   []string          // the model's words, in the order written
	attrs  map[string]string // what makes another product when it differs
	sizes  []string          // "16g", "1t"
}

var (
	latinRun   = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9\s\-_/.+()'’:&]*`)
	speedRe    = regexp.MustCompile(`(\d{4,5})\s*(?:mhz|مگاهرتز)`)
	latencyRe  = regexp.MustCompile(`cl\s?-?(\d{2})\b`)
	wattsRe    = regexp.MustCompile(`\b(\d{3,4})\s*(?:w\b|watt|وات)`)
	ddrRe      = regexp.MustCompile(`\bddr\s?([345])`)
	boardDDRRe = regexp.MustCompile(`\bd([45])\b`)
	revisionRe = regexp.MustCompile(`\b(?:rev\.?\s*|v)(\d)\.(\d|x)`)
	atxRe      = regexp.MustCompile(`\batx\s?v?(3)(?:\.(\d))?`)
	voltageRe  = regexp.MustCompile(`\d(?:\.\d+)?\s*(?:ولت|volt|v\b)`)
	pinsRe     = regexp.MustCompile(`\d+\s*(?:پین|pin)`)
	timingsRe  = regexp.MustCompile(`\b\d{2}(?:-\d{2,3}){2,3}\b`)
	pcSpeedRe  = regexp.MustCompile(`\bpc[345][-. ]?\d{4,5}[a-z]*`)
	pcieRe     = regexp.MustCompile(`\b(?:pci-?e|pci express)\s*(?:gen\s*)?\d?(?:\.\d)?(?:\s*x\s?\d)?|\bgen\s?\d(?:\.\d)?(?:\s*x\s?\d|x\d)?`)
	m2Re       = regexp.MustCompile(`\bm\.?\s?2\b|\b22(?:80|42|30)\b`)
	sataRe     = regexp.MustCompile(`\bsata(?:\s*(?:iii|3(?:\.0)?))?\b`)
	efficiency = regexp.MustCompile(`\b80\s?(?:\+|plus)(?:\s*(?:white|bronze|silver|gold|platinum|titanium))?`)
	socketRe   = regexp.MustCompile(`\blga\s?\d{3,4}\b|\bam[45]\b`)
)

// plain are the words that describe any part of a category and never name one.
var plain = map[builder.Category]map[string]bool{
	builder.Memory:      wordSet("udimm sodimm dimm so u desktop laptop pc gaming single dual channel kit headsink heatsink cl xmp ram"),
	builder.Storage:     wordSet("nvme ssd hdd hard disk drive drives inch iii hs sata rpm gaming nas surveillance"),
	builder.Graphics:    wordSet("radeon gddr5 gddr6 gddr6x gddr7 pcie desktop"),
	builder.CPU:         wordSet("core lake alder raptor rocket comet coffee arrow refresh skylake ivy sandy bridge haswell kaby desktop box boxed tray try"),
	builder.Power:       wordSet("bronze platinum titanium atx watt w full modular non semi computer power"),
	builder.Motherboard: wordSet("atx matx micro intel amd"),
	builder.Cooler:      wordSet("air liquid fan computer"),
	builder.Case:        wordSet("gaming atx matx mid tower computer"),
}

// colourCodes are the letters makers put on a model for its colour.
var colourCodes = wordSet("bk wh")

// read takes a title apart.
func read(category builder.Category, t Title) facts {
	fa, _ := persianSizes(sameLetters.Replace(t.Fa))
	en := sameLetters.Replace(t.En)
	if strings.TrimSpace(fa) == "" {
		fa, en = en, ""
	}
	// What a title says of a product's attributes counts wherever it is.
	text := strings.ToLower(splitScripts(persianDigit.Replace(fa)))
	f := facts{makers: makersOf(fa + " " + en), attrs: map[string]string{}}
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(text, p) })
	}
	first := func(re *regexp.Regexp) string {
		if m := re.FindStringSubmatch(text); m != nil {
			return m[1]
		}
		return ""
	}
	f.attrs["condition"] = "new"
	if has("استوک", "دست دوم", "کارکرده", "open box", "رو دستگاهی", "refurbished") {
		f.attrs["condition"] = "used"
	}
	if m := revisionRe.FindStringSubmatch(text); m != nil {
		f.attrs["revision"] = m[1] + "." + m[2]
	}
	switch category {
	case builder.Memory:
		f.attrs["ddr"], f.attrs["speed"], f.attrs["latency"] = first(ddrRe), first(speedRe), first(latencyRe)
		switch {
		case has("لپ تاپ", "لپتاپ", "sodimm", "so-dimm", "so dimm", "laptop"):
			f.attrs["kind"] = "laptop"
		case has("دسکتاپ", "کامپیوتر", "udimm", "u-dimm", "desktop"):
			f.attrs["kind"] = "desktop"
		}
		switch {
		case has("دو کاناله", "دوکاناله", "dual channel", "دو ماژول"):
			f.attrs["channel"] = "dual"
		case has("تک کاناله", "single channel", "تک ماژول"):
			f.attrs["channel"] = "single"
		}
	case builder.Motherboard:
		if f.attrs["ddr"] = first(boardDDRRe); f.attrs["ddr"] == "" {
			f.attrs["ddr"] = first(ddrRe)
		}
	case builder.CPU:
		switch {
		case has("tray", "تری", " try"):
			f.attrs["pack"] = "tray"
		case has("box", "باکس"):
			f.attrs["pack"] = "box"
		}
	case builder.Power:
		f.attrs["watts"] = first(wattsRe)
		if m := atxRe.FindStringSubmatch(text); m != nil {
			f.attrs["atx"] = m[1]
		}
	case builder.Storage:
		sata, m2, pcie := sataRe.MatchString(text), m2Re.MatchString(text), has("pcie", "nvme")
		switch {
		case has("ssd", "اس اس دی") && pcie:
			f.attrs["slot"] = "nvme"
		case has("ssd", "اس اس دی") && m2:
			f.attrs["slot"] = "m2" // SATA or NVMe
		case has("ssd", "اس اس دی") && sata:
			f.attrs["slot"] = "sata"
		}
		if colourIsLine(fa, en) {
			for _, line := range []string{"blue", "green", "red", "black", "purple", "gold"} {
				if slices.Contains(tokenize(text), line) {
					f.attrs["line"] = line
				}
			}
		}
	}
	f.code, f.sizes = code(category, fa, en, f.makers)
	return f
}

// code returns the words that name the model: the Latin text after "مدل",
// without the maker, the attributes and the words that only describe. A
// title without that word is read whole.
func code(category builder.Category, fa, en string, makers []string) (words, sizes []string) {
	latin := strings.Join(latinRun.FindAllString(persianDigit.Replace(fa), -1), " ")
	for _, t := range tokenize(latin + " " + en) {
		if sizeToken.MatchString(t) && !slices.Contains(sizes, t) {
			sizes = append(sizes, t)
		}
	}
	for _, text := range []string{modelText(fa), latin, en} {
		if words = codeWords(category, text, makers); len(words) > 0 {
			return words, sizes
		}
	}
	return nil, sizes
}

// modelText is the Latin text right after "مدل" ("model"), which every shop
// writes before the maker's own name for the product.
func modelText(fa string) string {
	fa = persianDigit.Replace(fa)
	for _, part := range strings.Split(fa, "مدل")[1:] {
		at := latinRun.FindStringIndex(part)
		if at == nil {
			continue
		}
		// Persian words before it mean the model itself is written in Persian.
		if strings.IndexFunc(part[:at[0]], unicode.IsLetter) >= 0 {
			continue
		}
		return part[at[0]:at[1]]
	}
	return ""
}

func codeWords(category builder.Category, text string, makers []string) []string {
	s := strings.ToLower(text)
	strip := []*regexp.Regexp{voltageRe, pinsRe, socketRe}
	switch category {
	case builder.Memory:
		strip = append(strip, timingsRe, speedRe, latencyRe, ddrRe, pcSpeedRe)
	case builder.Storage:
		strip = append(strip, pcieRe, m2Re, sataRe)
	case builder.Power:
		strip = append(strip, efficiency, revisionRe, atxRe, wattsRe, pcieRe)
	case builder.Motherboard:
		strip = append(strip, revisionRe, ddrRe, boardDDRRe)
	}
	for _, re := range strip {
		s = re.ReplaceAllString(s, " ")
	}
	for _, name := range latinMakers {
		if slices.Contains(makers, name.en) {
			s = name.re.ReplaceAllString(s, " ")
		}
	}
	lines := colourIsLine(text) || slices.Contains(makers, "westerndigital")
	var out []string
	for _, t := range tokenize(s) {
		switch {
		case sizeToken.MatchString(t), plain[category][t], colourCodes[t], noise[t]:
			continue
		case lines && (colours[t] || t == "purple" || t == "wd"):
			continue
		case category == builder.Memory && (allDigits(t) && len(t) != 3):
			continue
		}
		if t == "kvr" {
			t = "value" // Kingston ValueRAM's part numbers
		}
		out = append(out, t)
	}
	return out
}

// attributes are the names of facts.attrs, in a fixed order.
var attributes = []string{"condition", "revision", "ddr", "speed", "latency", "kind", "channel", "pack", "watts", "atx", "slot", "line"}

// Conflicts reports whether the titles name two makers, sizes or other
// attributes that cannot be one product, whatever a model says of them.
func Conflicts(category builder.Category, a, b Title) bool {
	f, g := read(category, a), read(category, b)
	f.code, g.code = []string{"model0"}, []string{"model0"}
	return f.compare(category, g) == Different
}

func (f facts) compare(category builder.Category, g facts) Likeness {
	if len(f.makers) > 0 && len(g.makers) > 0 && !slices.ContainsFunc(f.makers, func(m string) bool { return slices.Contains(g.makers, m) }) {
		return Different
	}
	if len(f.sizes) > 0 && len(g.sizes) > 0 && !slices.ContainsFunc(f.sizes, func(s string) bool { return slices.Contains(g.sizes, s) }) {
		return Different
	}
	sure := true
	a, b := joinCode(f.code), joinCode(g.code)
	// A memory part number says what a title leaves out: CT16G4DFRA32A is a
	// single stick.
	partNumber := category == builder.Memory && a == b && len(a) >= 10 && hasDigit(a)
	for _, name := range attributes {
		switch x, y := f.attrs[name], g.attrs[name]; {
		case x == y:
		case x == "" || y == "":
			switch {
			case name == "line", name == "slot" && x != "m2" && y != "m2":
				// A drive's slot and colour line follow from its model.
			case name == "watts" && (strings.Contains(joinCode(f.code), x+y) || strings.Contains(joinCode(g.code), x+y)):
				// "600 وات ... W600" and "W600".
			case partNumber && name != "condition":
			default:
				sure = false
			}
		case name == "revision" && x[0] == y[0] && (strings.HasSuffix(x, "x") || strings.HasSuffix(y, "x")):
		case name == "slot" && (x == "m2" || y == "m2"):
			sure = sure && x != "sata" && y != "sata"
		default:
			return Different
		}
	}
	if (len(f.sizes) == 0) != (len(g.sizes) == 0) && (category == builder.Memory || category == builder.Storage || category == builder.Graphics) {
		sure = false
	}
	knownMaker := len(f.makers) > 0 && len(g.makers) > 0
	if len(f.code) == 0 || len(g.code) == 0 {
		// "16 GB DDR4 3200 by Crucial" and the same with a part number: only
		// memory is sold without a model, by its maker and numbers.
		if category == builder.Memory && knownMaker && len(f.sizes) > 0 && len(g.sizes) > 0 {
			if len(f.code) == 0 && len(g.code) == 0 && sure && f.attrs["speed"] != "" {
				return Same
			}
			return Unsure
		}
		return Different
	}
	if category == builder.CPU && !sameNumbers(f.code, g.code) {
		return Different // 14700, 14700K and 14700KF
	}
	if a == b || sameWords(f.code, g.code) {
		if sure && (knownMaker || len(a) >= 5 && hasDigit(a)) {
			return Same
		}
		return Unsure
	}
	if within(f.code, g.code) || within(g.code, f.code) {
		return Unsure
	}
	if category == builder.Case || category == builder.Cooler {
		// A last B or W is often the colour: "FG-730B" and "FG-730W".
		if x, y := strings.TrimRight(a, "bw"), strings.TrimRight(b, "bw"); x == y && len(x) >= 4 && hasDigit(x) {
			return Unsure
		}
	}
	return Different
}

func sameWords(a, b []string) bool {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	return slices.Equal(a, b)
}

// sameNumbers reports whether two processors have the same model number.
func sameNumbers(a, b []string) bool {
	numbers := func(words []string) []string {
		var out []string
		for _, w := range words {
			n := 0
			for _, r := range w {
				if unicode.IsDigit(r) {
					n++
				}
			}
			if n >= 3 {
				out = append(out, w)
			}
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(numbers(a), numbers(b))
}

// within reports whether code b holds all of code a, however either is split:
// "AQ-15TG-B" holds "aq15" and "b". A word counts only between the places a
// code can be split, so "f" is not in "wifi" nor "wd500" in "wd5000".
func within(a, b []string) bool {
	if holdsPiece(b, strings.Join(a, "")) {
		return len(strings.Join(a, "")) >= 3
	}
	named := 0
	for _, w := range a {
		if !slices.Contains(b, w) && !holdsPiece(b, w) {
			return false
		}
		named += len(w)
	}
	return named >= 3
}

func holdsPiece(code []string, piece string) bool {
	// edges are the places the joined code can be split.
	var s strings.Builder
	edges := map[int]bool{}
	for _, w := range code {
		edges[s.Len()] = true
		for i := 1; i < len(w); i++ {
			if isDigit(w[i]) != isDigit(w[i-1]) {
				edges[s.Len()+i] = true
			}
		}
		s.WriteString(w)
	}
	edges[s.Len()] = true
	joined := s.String()
	for at := 0; piece != ""; at++ {
		i := strings.Index(joined[at:], piece)
		if i < 0 {
			return false
		}
		at += i
		// One shop writes Lexar's NM610 as LNM610.
		if (edges[at] || at == 1 && len(piece) >= 5) && edges[at+len(piece)] {
			return true
		}
	}
	return false
}

// kinds lists, per category, the words one of which a part's title holds,
// and those that say it is something else.
var kinds = map[builder.Category]struct{ is, not []string }{
	builder.Case:        {[]string{"کیس", "case"}, []string{"کاور", "ایرپاد", "گوشی", "قاب", "کامپیوتر اداری", "کامپیوتر دسکتاپ", "اسمبل"}},
	builder.Motherboard: {[]string{"مادربرد", "مادر برد", "مین برد", "motherboard", "mainboard"}, []string{"لپ تاپ"}},
	builder.CPU:         {[]string{"پردازنده", "سی پی یو", "cpu", "processor"}, []string{"خنک", "کولر", "فن ", "لپ تاپ", "گرافیک", "کامپیوتر اداری", "کامپیوتر دسکتاپ"}},
	builder.Cooler:      {[]string{"خنک", "کولر", " فن ", "cooler", "fan"}, []string{"لپ تاپ", "گوشی", "کیس کامپیوتر", "آبی پوش"}},
	builder.Memory:      {[]string{"رم ", "حافظه رم", "ram", "memory"}, []string{"گوشی", "تبلت", "اینچ", "کامپیوتر اداری", "کارت حافظه"}},
	builder.Storage:     {[]string{"اس اس دی", "هارد", "ssd", "hdd", "hard"}, []string{"اکسترنال", "لپ تاپ", "گوشی", "باکس هارد", "کابل", "کامپیوتر اداری", "قاب", "تبدیل"}},
	builder.Graphics:    {[]string{"گرافیک", "graphic", "vga"}, []string{"لپ تاپ", "کامپیوتر اداری", "تبلت"}},
	builder.Power:       {[]string{"منبع تغذیه", "پاور", "power supply", "psu"}, []string{"پاوربانک", "پاور بانک", "لپ تاپ", "سوییچ", "رم ", "اس اس دی", "هارد", "فلش"}},
}

// others lists, per category, phrases that name another product however the
// rest of the title reads: a case fan's title holds the word for case, and
// models have taken it for one. A case that comes with fans writes "fan"
// after "case", never "case fan".
var others = map[builder.Category][]string{
	builder.Case:   {"فن کیس", "case fan", "هاب فن", "کنترلر فن", "fan hub", "fan controller"},
	builder.Cooler: {"فن کیس", "case fan"},
}

// IsOther reports whether a title surely names another product than the
// category's part, whatever a model said of it.
func IsOther(category builder.Category, t Title) bool {
	text := " " + strings.Join(strings.Fields(strings.ToLower(sameLetters.Replace(t.Fa+" "+t.En))), " ") + " "
	return slices.ContainsFunc(others[category], func(p string) bool { return strings.Contains(text, p) })
}

// IsKind reports whether a title plainly names a part of the category: a
// search for a case also returns office PCs of the same name.
func IsKind(category builder.Category, t Title) bool {
	k, ok := kinds[category]
	if !ok || IsOther(category, t) {
		return false
	}
	text := " " + strings.ToLower(sameLetters.Replace(t.Fa+" "+t.En)) + " "
	has := func(p string) bool { return strings.Contains(text, p) }
	return slices.ContainsFunc(k.is, has) && !slices.ContainsFunc(k.not, has)
}

// Sure reports whether a title names the category, a known maker and a model:
// enough to store the listing as a part when no model could check it.
func Sure(category builder.Category, t Title) bool {
	if !IsKind(category, t) {
		return false
	}
	f := read(category, t)
	return len(f.makers) > 0 && len(f.code) > 0 && f.attrs["kind"] != "laptop"
}

// kindWord is what shops call a part of the category in a title.
var kindWord = map[builder.Category]string{
	builder.Case: "کیس", builder.Motherboard: "مادربرد", builder.CPU: "پردازنده", builder.Cooler: "خنک کننده",
	builder.Memory: "رم", builder.Storage: "اینترنال", builder.Graphics: "کارت گرافیک", builder.Power: "منبع تغذیه",
}

// Queries are the searches that may find the part in a shop whose search
// missed it under another shop's full title, best first: the kind, maker and
// model, then the maker and model alone, each as the title writes them.
func Queries(category builder.Category, t Title) []string {
	f := read(category, t)
	var model []string
	for _, w := range strings.FieldsFunc(modelText(sameLetters.Replace(t.Fa)), func(r rune) bool {
		return unicode.IsSpace(r) || strings.ContainsRune("()،,", r)
	}) {
		lower := strings.ToLower(w)
		names := slices.ContainsFunc(tokenize(w), func(p string) bool { return slices.Contains(f.code, p) }) ||
			category == builder.Motherboard && (ddrRe.MatchString(lower) || boardDDRRe.MatchString(lower))
		if category == builder.CPU && (lower == "tray" || lower == "box" || lower == "core") {
			names = false // shops find "i7 14700" but not "Core i7 14700 Tray"
		}
		if names && !slices.Contains(model, w) {
			model = append(model, w)
		}
	}
	if len(model) == 0 {
		model = f.code
	}
	maker := ""
	text := persianSize.ReplaceAllString(sameLetters.Replace(splitScripts(persianDigit.Replace(t.Fa))), " ")
	text = " " + strings.Join(strings.Fields(text), " ") + " "
	for _, b := range brands {
		if strings.Contains(text, " "+b.fa+" ") {
			maker = b.fa
			break
		}
	}
	name := strings.Join(model, " ")
	size := ""
	if category == builder.Memory || category == builder.Storage {
		if len(f.sizes) > 0 {
			size = strings.NewReplacer("g", " گیگابایت", "t", " ترابایت").Replace(f.sizes[0])
		}
	}
	if category == builder.Memory {
		extra := []string{}
		if f.attrs["ddr"] != "" {
			extra = append(extra, "DDR"+f.attrs["ddr"])
		}
		if f.attrs["speed"] != "" {
			extra = append(extra, f.attrs["speed"])
		}
		size = strings.Join(append(extra, size), " ")
	}
	var out []string
	for _, parts := range [][]string{{kindWord[category], maker, name, size}, {maker, name}} {
		q := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
		if name == "" && (maker == "" || category != builder.Memory || len(out) > 0) {
			continue
		}
		if q != "" && !slices.Contains(out, q) {
			out = append(out, q)
		}
	}
	return out
}
