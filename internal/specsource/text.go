package specsource

import (
	"html"
	"regexp"
	"strings"
)

const maxTextRunes = 20000

var (
	reDropped  = regexp.MustCompile(`(?is)<script\b.*?</script\s*>|<style\b.*?</style\s*>|<noscript\b.*?</noscript\s*>|<!--.*?-->`)
	reUnclosed = regexp.MustCompile(`(?is)<(?:script|style|noscript)\b.*$`)
	reTitle    = regexp.MustCompile(`(?is)<title\b[^>]*>(.*?)</title\s*>`)
	reTag      = regexp.MustCompile(`(?s)<[^>]*>`)
)

// collapse unescapes entities and squeezes all whitespace to single spaces.
func collapse(s string) string {
	return strings.Join(strings.Fields(html.UnescapeString(s)), " ")
}

// htmlToText returns the page title and its visible text, capped at
// maxTextRunes runes.
func htmlToText(src string) (title, text string) {
	if m := reTitle.FindStringSubmatch(src); m != nil {
		title = collapse(reTag.ReplaceAllString(m[1], " "))
	}
	body := reDropped.ReplaceAllString(src, " ")
	body = reUnclosed.ReplaceAllString(body, " ")
	body = reTitle.ReplaceAllString(body, " ")
	body = reTag.ReplaceAllString(body, " ")
	return title, truncateRunes(collapse(body), maxTextRunes)
}

func truncateRunes(s string, n int) string {
	if len(s) <= n { // fewer bytes than the cap means fewer runes too
		return s
	}
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
