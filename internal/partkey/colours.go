package partkey

import (
	"slices"
	"strings"
	"unicode"
)

// colours are the colour words shops write. A product's colour never makes it
// another part, so they are left out when titles are compared.
var colours = map[string]bool{
	"black": true, "مشکی": true, "سیاه": true, "بلک": true, "white": true, "سفید": true, "وایت": true,
	"red": true, "قرمز": true, "زرشکی": true, "blue": true, "آبی": true, "ابی": true, "سرمه": true,
	"green": true, "سبز": true, "pink": true, "صورتی": true,
	"gray": true, "grey": true, "خاکستری": true, "طوسی": true,
	"silver": true, "نقره": true, "gold": true, "طلایی": true,
	"orange": true, "نارنجی": true, "yellow": true, "زرد": true, "purple": true, "بنفش": true,
	"brown": true, "قهوه": true, "beige": true, "بژ": true, "کرم": true,
}

// colourWords returns the words of a title that name its colour. Words that
// only look like one are left out: the maker Green, a power supply's
// efficiency grade ("80 Plus Gold"), "آبی" for a water cooler, and the drive
// lines WD Blue, Green, Red and Black.
func colourWords(title string) map[string]bool {
	if colourIsLine(title) {
		return nil
	}
	text := strings.ToLower(sameLetters.Replace(title))
	words := strings.FieldsFunc(splitScripts(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(text, p) })
	}
	power := has("منبع تغذیه", "power supply", "psu", "80 plus", "80+", "80plus")
	cooler := has("خنک", "کولر")
	maker := brandOf("", title) == "green"
	out := map[string]bool{}
	for i, w := range words {
		switch {
		case !colours[strings.TrimSuffix(w, "رنگ")]: // "سفیدرنگ"
			continue
		case w == "green" && (maker || i == 0):
			continue
		case power && (w == "gold" || w == "silver" || i > 0 && (words[i-1] == "plus" || words[i-1] == "80")):
			continue
		case cooler && (w == "آبی" || w == "ابی"):
			continue
		}
		out[w] = true
		if i > 0 && words[i-1] == "رنگ" || i+1 < len(words) && words[i+1] == "رنگ" {
			out["رنگ"] = true
		}
	}
	return out
}

// colourIsLine reports whether a colour word in the titles names a product
// line: WD sells Blue, Green, Red and Black drives, which are not one drive in
// four colours.
func colourIsLine(titles ...string) bool {
	text := strings.ToLower(sameLetters.Replace(strings.Join(titles, " ")))
	return strings.Contains(text, "وسترن") || strings.Contains(text, "western digital") || slices.Contains(tokenize(text), "wd")
}

// splitScripts puts a space where Latin text runs into Persian ("Flowمشکی").
func splitScripts(s string) string {
	var b strings.Builder
	var last rune
	for _, r := range s {
		if unicode.IsLetter(r) && unicode.IsLetter(last) && (r < unicode.MaxASCII) != (last < unicode.MaxASCII) {
			b.WriteByte(' ')
		}
		b.WriteRune(r)
		last = r
	}
	return b.String()
}
