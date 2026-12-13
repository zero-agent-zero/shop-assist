package interview

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/partkey"
	"shop-assist/internal/shop"
	"shop-assist/internal/specparse"
)

const (
	maxPerSource  = 6 // candidates per category
	minPerSlot    = 8 // candidates below which a slot's next query runs too
	maxTitleRunes = 100
)

// candidate is one part the AI may pick for a slot: every shop's sellable
// offer of it, with product the cheapest in-stock one (the offer Go picks).
type candidate struct {
	id       string // "p:<partId>", or "p:<shop:listing>" for a part not stored yet
	slot     builder.Category
	category builder.Category
	product  shop.Listing
	offers   []shop.Listing // cheapest first; offers[0] == product
	units    int            // packs the build takes (memory sticks), 0 means 1
	specs    builder.Specs  // read from the title: a drive's type and capacity
}

func (c candidate) title() string { return strings.TrimSpace(c.product.Title) }

func (c candidate) price() int64 { return *c.product.PriceTomans }

func (c candidate) count() int { return max(c.units, 1) }

// line is the price of every pack the build takes.
func (c candidate) line() int64 { return c.price() * int64(c.count()) }

func findCandidate(list []candidate, id string) (candidate, bool) {
	i := slices.IndexFunc(list, func(c candidate) bool { return c.id == id })
	if i < 0 {
		return candidate{}, false
	}
	return list[i], true
}

func sellable(p shop.Listing) bool {
	return !p.Ref.IsZero() && p.InStock && p.PriceTomans != nil && *p.PriceTomans > 0 && *p.PriceTomans <= builder.MaxPriceTomans &&
		strings.TrimSpace(p.Title) != ""
}

func targetTomans(needs Needs, category builder.Category) int64 {
	return int64(needs.Parts[category].Share * float64(needs.BudgetTomans))
}

func unavailable(what string, err error) error {
	return fmt.Errorf("%w: %s: %v", ErrUnavailable, what, err)
}

// candidates searches every shop live for every needed slot, keeps the
// sellable results of the chosen brand that fit the chosen size (priceTargets
// then keeps a few of each). When the first search
// leaves nothing of the chosen size, a second one names the size. Stored
// catalog parts are never candidates. Candidates are not pre-filtered by
// specs: compatibility is checked after the pick. Every needed slot gets at
// least one candidate, or the suggestion is unavailable.
func (s *Suggester) candidates(ctx context.Context, needs Needs) (map[builder.Category][]candidate, error) {
	lists := make([][]candidate, len(slotOrder))
	errs := make([]error, len(slotOrder))
	// The slots are searched at once; two drives, of one category, in turn, so
	// they never store the same listings at the same time.
	byCategory := map[builder.Category][]int{}
	for i, slot := range slotOrder {
		if _, ok := needs.Parts[slot]; ok {
			byCategory[categoryOf(slot)] = append(byCategory[categoryOf(slot)], i)
		}
	}
	var wg sync.WaitGroup
	for _, slots := range byCategory {
		wg.Go(func() {
			for _, i := range slots {
				lists[i], errs[i] = s.slotCandidates(ctx, needs, slotOrder[i])
			}
		})
	}
	wg.Wait()
	out := map[builder.Category][]candidate{}
	for i, slot := range slotOrder {
		if errs[i] != nil {
			return nil, errs[i]
		}
		if lists[i] != nil {
			out[slot] = lists[i]
		}
	}
	return out, nil
}

// slotSitePages is how many of each shop's result pages a slot's first search
// reads: about 40 to 60 listings a shop, so the shortlist is chosen from the
// shop's range and not from the dozen it happens to list first.
const slotSitePages = 2

// slotCandidates is candidates for one slot.
func (s *Suggester) slotCandidates(ctx context.Context, needs Needs, slot builder.Category) ([]candidate, error) {
	need := needs.Parts[slot]
	brand := brandFor(needs, slot)
	queries := []string{slotQuery(needs, slot, need.Query)}
	if word := sizeWord(needs, slot); word != "" {
		// Most of a plain search is of other sizes, so the size is named first.
		queries = slices.Insert(queries, 0, slotQuery(needs, slot, need.Query+" "+word))
	}
	enough := 1 // queries that run whatever they find
	if slot == builder.Motherboard && slices.Contains(needs.Priorities, PriorityWifi) {
		// A plain search shows few boards with Wi-Fi, and one for Wi-Fi alone
		// would hide the cheaper boards a tight budget needs.
		queries = slices.Insert(queries, 0, slotQuery(needs, slot, need.Query+" WIFI"))
		enough = 2
	}
	queries = append(queries, allowedQueries(needs, slot, need.Query)...)
	var list []candidate
	unchecked := false
	for i, query := range queries {
		if i >= enough && len(list) >= minPerSlot {
			break
		}
		found, _, err := s.searchDeep(ctx, query, slotSitePages)
		if err != nil {
			return nil, unavailable("shop search", err)
		}
		var observed []shop.Listing
		for _, product := range found {
			text := titleText(product)
			if sellable(product) && matchesSlot(needs, slot, product.Title+" "+product.TitleEn) && fitsSlot(slot, text) {
				observed = append(observed, product)
			}
		}
		var missed bool
		observed, missed = s.checked(ctx, slot, observed)
		unchecked = unchecked || missed
		s.store(ctx, needs, slot, observed)
		for _, group := range s.groupParts(ctx, slot, observed) {
			if _, dup := findCandidate(list, group.id); dup {
				continue
			}
			cand, ok := fitNeed(needs, group.candidate(slot), titleText(group.offers[0]))
			if ok {
				list = append(list, cand)
			}
		}
	}
	if m, ok := slotMaker(needs, slot); ok {
		brand = strings.TrimSpace(brand + " " + m.id) // for the error below
	}
	switch {
	case len(list) == 0 && unchecked:
		// Not the shops' lack: say so, rather than blame the choice.
		return nil, fmt.Errorf("%w: %s results not checked", ErrAISlow, slot)
	case len(list) == 0 && sized(needs, slot):
		return nil, fmt.Errorf("%w: no %s %s of the chosen size", ErrChoiceUnavailable, brand, slot)
	case len(list) == 0 && (brand != "" || len(excludedFor(needs, slot)) > 0):
		return nil, fmt.Errorf("%w: no %s %s candidates", ErrBrandUnavailable, brand, slot)
	case len(list) == 0:
		return nil, fmt.Errorf("%w: no %s candidates", ErrUnavailable, slot)
	}
	if slot == builder.Graphics {
		list = withoutDisplayOnly(list)
	}
	return list, nil
}

// sized reports whether the visitor chose a size for the slot's part.
func sized(needs Needs, slot builder.Category) bool {
	switch slot {
	case builder.Memory:
		return needs.MemoryGB > 0
	case builder.Storage:
		return needs.SSDGB > 0
	case SlotHDD:
		return needs.HDDGB > 0
	}
	return false
}

// sizeWord is the chosen size as shop titles write it, or "".
func sizeWord(needs Needs, slot builder.Category) string {
	gb := 0
	switch slot {
	case builder.Memory:
		if needs.MemoryGB > 0 {
			gb = needs.MemoryGB / needs.MemorySticks
		}
	case builder.Storage:
		gb = needs.SSDGB
	case SlotHDD:
		gb = needs.HDDGB
	}
	switch {
	case gb == 0:
		return ""
	case gb >= 1000 && gb%1000 == 0:
		return strconv.Itoa(gb/1000) + " ترابایت"
	}
	return strconv.Itoa(gb) + " گیگابایت"
}

var (
	ddrType  = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])ddr ?([45])(?:[^0-9]|$)`)
	boardDDR = regexp.MustCompile(`(?i)(?:^|[\s\-_/(])d([45])(?:$|[\s\-_/)])`)
)

var intelF = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])\d{4,5}k?f(?:$|[^a-z0-9])`)

// intelWithoutGraphics reports an Intel desktop CPU whose model ends in F or
// KF (12100F, 14600KF): Intel's mark for no built-in graphics.
func intelWithoutGraphics(text string) bool {
	lower := strings.ToLower(text)
	intel := strings.Contains(lower, "intel") || strings.Contains(text, "اینتل") || strings.Contains(lower, "core")
	return intel && intelF.MatchString(text)
}

// memoryTypeOf reads the memory type a title names: "DDR4" or "DDR5", and on
// a motherboard also the makers' short "D4" (PRIME H610M-K D4). "" when it
// names none or both.
func memoryTypeOf(text string, board bool) string {
	found := map[string]bool{}
	for _, m := range ddrType.FindAllStringSubmatch(text, -1) {
		found["DDR"+m[1]] = true
	}
	if board {
		for _, m := range boardDDR.FindAllStringSubmatch(text, -1) {
			found["DDR"+m[1]] = true
		}
	}
	if len(found) != 1 {
		return ""
	}
	for t := range found {
		return t
	}
	return ""
}

// fitNeed fills in what the title says a candidate is and reports whether it
// fits the chosen size: a memory pack whose sticks are the chosen size and
// add up to the chosen layout (units is then the packs needed), or a drive of
// the chosen capacity.
func fitNeed(needs Needs, c candidate, text string) (candidate, bool) {
	switch c.category {
	case builder.Memory:
		if needs.MemoryGB == 0 {
			return c, true
		}
		sticks, stickGB := memoryPack(text)
		if sticks == 0 || stickGB != needs.MemoryGB/needs.MemorySticks || needs.MemorySticks%sticks != 0 {
			return c, false
		}
		c.units = needs.MemorySticks / sticks
		c.specs = builder.Specs{StickGB: stickGB, Sticks: sticks, Memory: memoryTypeOf(text, false)}
		return c, c.units <= builder.MaxMemoryCount
	case builder.Motherboard:
		c.specs = specparse.FromTitle(builder.Motherboard, text)
		if named := memoryTypeOf(text, true); named != "" {
			c.specs.Memory = named
		}
	case builder.CPU:
		c.specs = specparse.FromTitle(builder.CPU, text)
		if intelWithoutGraphics(text) {
			no := false
			c.specs.IntegratedGraphics = &no
		}
	case builder.Storage:
		c.specs.DriveType = driveTypeOf(c.slot, text)
		if gb := capacityGB(text); gb >= minDriveGB && gb <= maxDriveGB {
			c.specs.CapacityGB = gb
		}
		want := needs.SSDGB
		if c.slot == SlotHDD {
			want = needs.HDDGB
		}
		return c, want == 0 || c.specs.CapacityGB == want
	}
	return c, true
}

func sign(v int64) int64 {
	switch {
	case v < 0:
		return -1
	case v > 0:
		return 1
	}
	return 0
}

// partGroup is one part's sellable offers from the shops, cheapest first.
type partGroup struct {
	id     string
	stored int64 // the stored part's id, 0 when none of its listings is stored
	offers []shop.Listing
}

func (g partGroup) candidate(slot builder.Category) candidate {
	return candidate{id: g.id, slot: slot, category: categoryOf(slot), product: g.offers[0], offers: g.offers}
}

// PartIDer is implemented by a part store that can say which stored part
// holds a listing.
type PartIDer interface {
	PartIDs(context.Context, []shop.Ref) (map[shop.Ref]int64, error)
}

// groupParts folds listings (already stored by observe) into parts: those
// stored under one part share it, the rest join a group when their model key
// matches, else stand alone. Offers are sorted cheapest first, and so are the
// groups. Go picks the cheapest in-stock offer, offers[0].
func (s *Suggester) groupParts(ctx context.Context, slot builder.Category, listings []shop.Listing) []partGroup {
	if len(listings) == 0 {
		return nil
	}
	var ids map[shop.Ref]int64
	if p, ok := s.o.Parts.(PartIDer); ok {
		refs := make([]shop.Ref, len(listings))
		for i, l := range listings {
			refs[i] = l.Ref
		}
		lookup, cancel := context.WithTimeout(ctx, time.Second)
		ids, _ = p.PartIDs(lookup, refs)
		cancel()
	}
	var groups []*partGroup
	byID := map[int64]*partGroup{}
	byKey := map[string]*partGroup{}
	byTitle := map[string]*partGroup{}
	for _, l := range listings {
		key := partkey.Key(string(categoryOf(slot)), "", l.TitleEn, l.Title)
		var g *partGroup
		if id := ids[l.Ref]; id != 0 {
			g = byID[id]
		}
		if g == nil && key != "" {
			g = byKey[key]
		}
		title := partkey.TitleKey(l.Title)
		if twin := byTitle[title]; g == nil && title != "" && twin != nil && (twin.stored == 0 || ids[l.Ref] == 0) {
			// Two stored parts with one title were kept apart by the matcher:
			// their specs disagree.
			g = twin
		}
		if g == nil {
			g = &partGroup{}
			groups = append(groups, g)
		}
		if id := ids[l.Ref]; id != 0 {
			byID[id] = g
			g.stored = id
			g.id = "p:" + strconv.FormatInt(id, 10)
		}
		if key != "" {
			byKey[key] = g
		}
		if title != "" {
			byTitle[title] = g
		}
		if !slices.ContainsFunc(g.offers, func(o shop.Listing) bool { return o.Ref == l.Ref }) {
			g.offers = append(g.offers, l)
		}
	}
	out := make([]partGroup, 0, len(groups))
	for _, g := range groups {
		slices.SortStableFunc(g.offers, func(a, b shop.Listing) int { return int(sign(*a.PriceTomans - *b.PriceTomans)) })
		if g.id == "" {
			g.id = "p:" + g.offers[0].Ref.String()
		}
		out = append(out, *g)
	}
	slices.SortStableFunc(out, func(a, b partGroup) int { return int(sign(*a.offers[0].PriceTomans - *b.offers[0].PriceTomans)) })
	return out
}
