package partkey

import (
	"regexp"
	"slices"
	"strings"

	"shop-assist/internal/builder"
)

// described lists, per category, the Latin words that describe a part and do
// not name it. One shop writes them and the next does not: "PCIe Gen4 x4 ...
// NQ780" and "NQ780 M.2 2280" are one drive.
var described = map[builder.Category]map[string]bool{
	builder.Storage:     wordSet("pcie pci e express nvme sata sata3 iii ssd hdd m 2 m2 gen3 gen4 gen5 gen 3 4 5 x2 x4 3x4 4x4 5x4 0 2280 2242 2230 2 5 inch internal"),
	builder.Memory:      wordSet("ddr3 ddr4 ddr5 udimm dimm u mhz desktop pc gaming"),
	builder.Graphics:    wordSet("radeon gddr5 gddr6 gddr6x gddr7 pcie rtx™ desktop"),
	builder.CPU:         wordSet("core lake alder raptor rocket comet coffee arrow refresh skylake ivy sandy bridge haswell kaby zen desktop"),
	builder.Power:       wordSet("80 plus bronze platinum titanium atx watt w full modular non semi"),
	builder.Motherboard: wordSet("ddr4 ddr5 rev 1 0 atx matx micro lga1700 lga1200 lga1851 am4 am5"),
	builder.Cooler:      wordSet("lga1700 lga1200 lga1851 lga1151 am4 am5 air liquid"),
	builder.Case:        wordSet("gaming atx matx mid tower"),
}

func wordSet(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

var (
	sizeToken  = regexp.MustCompile(`^[0-9]+[gt]$`)
	timing     = regexp.MustCompile(`^(cl?[0-9]{2}|[0-9]{4}(mhz)?)$`) // "cl22", "3200", "3200mhz"
	wattsToken = regexp.MustCompile(`^[0-9]{3,4}w$`)
)

// identityTokens are a title's model words without the words that only
// describe the part, in the order written. When those leave no more than a
// size, every model word is returned: nothing else tells the part apart.
func identityTokens(category builder.Category, titleEn, title string) []string {
	all := modelTokens(titleEn, title)
	out := slices.DeleteFunc(slices.Clone(all), func(w string) bool {
		return described[category][w] ||
			category == builder.Memory && timing.MatchString(w) ||
			category == builder.Power && wattsToken.MatchString(w)
	})
	named := 0
	for _, w := range out {
		if !sizeToken.MatchString(w) {
			named += len(w)
		}
	}
	if named < 3 {
		return all
	}
	return out
}

// IdentityWords are the words another shop's title must hold to be worth
// comparing with this one, sorted and without repeats. Like ModelWords it only
// suggests candidates.
func IdentityWords(category builder.Category, titleEn, title string) []string {
	out := identityTokens(category, titleEn, title)
	slices.Sort(out)
	return slices.Compact(out)
}

// ShortQuery is a search for the part by maker and model alone, for a shop
// whose search finds nothing for another shop's full title.
func ShortQuery(category builder.Category, titleEn, title string) string {
	words := slices.DeleteFunc(identityTokens(category, titleEn, title), sizeToken.MatchString)
	if len(words) == 0 {
		return ""
	}
	maker := ""
	for _, b := range brands {
		if strings.Contains(persianSize.ReplaceAllString(title, " "), b.fa) {
			maker = b.fa + " "
			break
		}
	}
	return maker + strings.Join(words[:min(len(words), 6)], " ")
}
