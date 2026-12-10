package specread

import (
	"context"
	"log"
	"net/url"
	"regexp"
	"strings"

	"shop-assist/internal/builder"
)

// ChipStore keeps board power per graphics chip. A Store may implement it.
type ChipStore interface {
	ChipPower(ctx context.Context, chip string) (watts int, sourceURL string, ok bool, err error)
	SaveChipPower(ctx context.Context, chip string, watts int, sourceURL string) error
}

var (
	persianDigits = strings.NewReplacer("۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9")
	chipPatterns  = []*regexp.Regexp{
		regexp.MustCompile(`(?i)\b(rtx|gtx|gt)\W{0,3}(\d{3,4})(?:\s*(ti\s+super|ti|super))?\b`),
		regexp.MustCompile(`(?i)\b(rx)\W{0,3}(\d{3,4})(?:\s*(xtx|xt|gre))?\b`),
		regexp.MustCompile(`(?i)\b(arc)\W{0,3}([ab]\d{3})\b`),
	}
	chipMemory = regexp.MustCompile(`(?i)\b(\d{1,2})\s*(?:gb|g\b|گیگ)`)
)

// GPUChip names the graphics chip in a card's title, with its memory size
// when the title gives one, since some chips come in versions with different
// board power (RTX 3050 6GB: 70 W, 8GB: 130 W). It is empty when no known
// chip is named.
func GPUChip(title string) string {
	title = persianDigits.Replace(title)
	for _, pattern := range chipPatterns {
		m := pattern.FindStringSubmatch(title)
		if m == nil {
			continue
		}
		chip := strings.ToLower(m[1] + " " + m[2])
		if len(m) > 3 && m[3] != "" {
			chip += " " + strings.ToLower(strings.Join(strings.Fields(m[3]), " "))
		}
		rest := title[strings.Index(title, m[0])+len(m[0]):]
		if mem := chipMemory.FindStringSubmatch(rest); mem != nil {
			chip += " " + strings.TrimLeft(mem[1], "0") + "gb"
		}
		return chip
	}
	return ""
}

// chipMakers state reference board power per chip.
var chipMakers = []string{"nvidia.com", "amd.com", "intel.com"}

func chipMakerSource(source string) bool {
	u, err := url.Parse(source)
	if err != nil || u.Scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, domain := range chipMakers {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

// fromChip fills a graphics card's missing board power from its chip's
// stored figure. No model call is made.
func (r *Reader) fromChip(ctx context.Context, category builder.Category, title string, res Result) Result {
	chips, ok := r.o.Store.(ChipStore)
	if category != builder.Graphics || !ok || res.Specs.PowerWatts != 0 || !res.MatchesCategory {
		return res
	}
	chip := GPUChip(title)
	if chip == "" {
		return res
	}
	ctx, cancel := context.WithTimeout(ctx, r.cacheTimeout)
	defer cancel()
	watts, source, found, err := chips.ChipPower(ctx, chip)
	if err != nil {
		log.Printf("specread: chip power for %q: %v", chip, err)
		return res
	}
	if !found {
		return res
	}
	res.Specs.PowerWatts = watts
	res.FieldSources = cloneSources(res.FieldSources)
	res.setSources([]string{"powerWatts"}, "web")
	if res.SourceURL == "" {
		res.SourceURL = source
	}
	return res
}

// rememberChip saves board power read from the chip maker for every card
// with the same chip.
func (r *Reader) rememberChip(ctx context.Context, category builder.Category, title string, specs builder.Specs, source string) {
	chips, ok := r.o.Store.(ChipStore)
	if category != builder.Graphics || !ok || specs.PowerWatts == 0 || !chipMakerSource(source) {
		return
	}
	chip := GPUChip(title)
	if chip == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, r.o.SaveTimeout)
	defer cancel()
	if err := chips.SaveChipPower(ctx, chip, specs.PowerWatts, source); err != nil {
		log.Printf("specread: save chip power for %q: %v", chip, err)
	}
}

func cloneSources(m map[string]string) map[string]string {
	out := make(map[string]string, len(m)+1)
	for k, v := range m {
		out[k] = v
	}
	return out
}
