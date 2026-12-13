package partkey

import (
	"slices"
	"sort"
	"strings"
	"unicode"
)

// colours maps the colour words shops write to one name each.
var colours = map[string]string{
	"black": "black", "مشکی": "black", "سیاه": "black", "بلک": "black",
	"white": "white", "سفید": "white", "وایت": "white",
	"red": "red", "قرمز": "red", "blue": "blue", "آبی": "blue", "ابی": "blue",
	"green": "green", "سبز": "green", "pink": "pink", "صورتی": "pink",
	"gray": "gray", "grey": "gray", "خاکستری": "gray", "طوسی": "gray",
	"silver": "silver", "نقره": "silver", "gold": "gold", "طلایی": "gold",
	"orange": "orange", "نارنجی": "orange", "yellow": "yellow", "زرد": "yellow",
	"purple": "purple", "بنفش": "purple", "brown": "brown", "قهوه": "brown",
	"beige": "beige", "بژ": "beige", "کرم": "beige", "سرمه": "blue", "زرشکی": "red",
}

// Colours returns the colours the listing's titles name, sorted and without
// repeats. Words that only look like one are left out: the maker Green, a
// power supply's efficiency grade ("80 Plus Gold") and "آبی" for a water
// cooler.
func Colours(titles ...string) []string {
	text := strings.ToLower(sameLetters.Replace(strings.Join(titles, " \n ")))
	words := strings.FieldsFunc(splitScripts(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	has := func(parts ...string) bool {
		return slices.ContainsFunc(parts, func(p string) bool { return strings.Contains(text, p) })
	}
	power := has("منبع تغذیه", "power supply", "psu", "80 plus", "80+", "80plus")
	cooler := has("خنک", "کولر")
	maker := brandOf("", strings.Join(titles, " ")) == "green"
	var out []string
	for i, w := range words {
		c := colours[strings.TrimSuffix(w, "رنگ")] // "سفیدرنگ"
		switch {
		case c == "":
			continue
		case w == "green" && (maker || i == 0):
			continue
		case power && (c == "gold" || c == "silver" || i > 0 && (words[i-1] == "plus" || words[i-1] == "80")):
			continue
		case cooler && (w == "آبی" || w == "ابی"):
			continue
		}
		out = append(out, c)
	}
	sort.Strings(out)
	return slices.Compact(out)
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

// ColoursDiffer reports whether both listings name a colour and share none:
// then they are different products, whatever else their titles say. When only
// one names a colour it says nothing.
func ColoursDiffer(a, b []string) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	return !slices.ContainsFunc(a, func(c string) bool { return slices.Contains(b, c) })
}
