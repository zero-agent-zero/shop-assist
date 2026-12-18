// Package partmatch asks a language model which listings of different shops
// are the same product, once per pair, and joins their parts so the offers
// can be compared. Go title rules (package partkey) catch titles that agree
// word for word; shops word the same product differently, so the model reads
// the titles. Its verdicts are kept per pair, so the cost is paid once.
package partmatch

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/partkey"
	"shop-assist/internal/postgres"
	"shop-assist/internal/shop"
)

// Chatter sends chat messages to a language model.
type Chatter interface {
	Chat(ctx context.Context, messages []llm.Message) (string, error)
}

// Store keeps verdicts per pair and joins stored parts.
type Store interface {
	PartIDs(ctx context.Context, refs []shop.Ref) (map[shop.Ref]int64, error)
	ListingMatches(ctx context.Context, pairs []postgres.MatchPair) (map[postgres.MatchPair]bool, error)
	SaveListingMatches(ctx context.Context, verdicts map[postgres.MatchPair]bool) error
	MergeListingParts(ctx context.Context, a, b shop.Ref) (bool, error)
}

// Options configures a Matcher.
type Options struct {
	Chat    Chatter
	Store   Store
	Allow   func() bool   // optional: the daily AI budget
	Timeout time.Duration // per call, default 10s
	// HedgeDelay is how long a call may go unanswered before a second one
	// starts beside it (default 7s): the relay stalls on some requests. A
	// comparison the model reasons over takes 4-10 s unstalled (2026-12-18),
	// so a shorter delay would mostly pay for a twin that is not faster.
	HedgeDelay time.Duration
	// Backoff is how long after a failed call the model is not asked again
	// (default 1 minute): a slow relay would delay every search by a timeout.
	Backoff time.Duration
	Now     func() time.Time
	// StoredOnly joins parts by stored verdicts and never asks the model. The
	// relay hangs when too many calls are in flight, so a flow that must
	// answer within a deadline (the interview) leaves the asking to searches.
	StoredOnly bool
}

// Matcher joins the parts of listings the model says are the same product.
type Matcher struct {
	o      Options
	mu     sync.Mutex
	failed time.Time // when the last call failed
}

// New builds a Matcher.
func New(o Options) *Matcher {
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Second
	}
	if o.HedgeDelay <= 0 {
		o.HedgeDelay = 7 * time.Second
	}
	if o.Backoff <= 0 {
		o.Backoff = time.Minute
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Allow == nil {
		o.Allow = func() bool { return true }
	}
	return &Matcher{o: o}
}

// maxListings bounds the titles of one model call.
const maxListings = 30

// maxCalls bounds the model calls of one comparison.
const maxCalls = 3

// maxTries bounds the calls made for one batch while the relay stalls.
const maxTries = 3

const maxTitleRunes = 160

// Merge looks at stored listings of a category (call it after they are
// observed): for listings of different shops whose pair has no stored
// verdict, it asks the model once, stores every answer, and joins the parts
// of the pairs it says are the same. Failures only leave the parts apart.
func (m *Matcher) Merge(ctx context.Context, category builder.Category, listings []shop.Listing) {
	m.Decide(ctx, category, listings)
}

// Decide is Merge, reporting whether every cross-shop pair of the stored
// listings now has a verdict. It is false when the model could not be asked
// (a failed call, the minute's pause after one, the daily budget): the
// caller may try again later.
func (m *Matcher) Decide(ctx context.Context, category builder.Category, listings []shop.Listing) (decided bool) {
	if m == nil || m.o.Store == nil || (m.o.Chat == nil && !m.o.StoredOnly) {
		return true
	}
	listings = dedupe(listings)
	if len(listings) < 2 {
		return true
	}
	refs := make([]shop.Ref, len(listings))
	for i, l := range listings {
		refs[i] = l.Ref
	}
	ids, err := m.o.Store.PartIDs(ctx, refs)
	if err != nil {
		log.Print("partmatch: could not look up stored parts")
		return false
	}
	// Only stored listings can be joined, and listings already sharing a part
	// need no verdict.
	var stored []shop.Listing
	for _, l := range listings {
		if ids[l.Ref] != 0 {
			stored = append(stored, l)
		}
	}
	pairs := crossPairs(stored, ids)
	if len(pairs) == 0 {
		return true
	}
	known, err := m.o.Store.ListingMatches(ctx, pairs)
	if err != nil {
		log.Print("partmatch: could not load verdicts")
		return false
	}
	// Titles that name one maker and model and disagree on nothing, colour aside, are the same
	// product: joined at once, whatever the model said or whether it can be asked.
	titles := make(map[shop.Ref]partkey.Title, len(stored))
	for _, l := range stored {
		titles[l.Ref] = partkey.Title{Fa: l.Title, En: l.TitleEn}
	}
	same := map[postgres.MatchPair]bool{}
	likely := map[postgres.MatchPair]bool{} // the titles leave it open
	for _, p := range pairs {
		a, b := titles[p.A], titles[p.B]
		like := partkey.Compare(category, a, b)
		if partkey.SameTitle(a.Fa, b.Fa) {
			like = partkey.Same
		}
		switch like {
		case partkey.Unsure:
			likely[p] = true
		case partkey.Same:
			known[p], same[p] = true, true
			if _, err := m.o.Store.MergeListingParts(ctx, p.A, p.B); err != nil {
				log.Print("partmatch: could not join parts")
			}
		}
	}
	if len(same) > 0 {
		if err := m.o.Store.SaveListingMatches(ctx, same); err != nil {
			log.Print("partmatch: could not save verdicts")
		}
	}
	if !m.o.StoredOnly {
		for _, batch := range batches(stored, ids, pairs, known, likely) {
			got := m.ask(ctx, category, batch, ids, known)
			if got == nil {
				break
			}
			for p, same := range got {
				known[p] = same
			}
		}
	}
	decided = true
	for _, p := range pairs {
		match, ok := known[p]
		if !ok && (likely[p] || len(stored) <= maxListings) {
			decided = false
		}
		// The model misses a kit's stick count or a laptop module at times.
		if !match || same[p] || partkey.Conflicts(category, titles[p.A], titles[p.B]) {
			continue
		}
		// Parts joined earlier in this loop change the ids, so each merge
		// is decided in the store.
		if _, err := m.o.Store.MergeListingParts(ctx, p.A, p.B); err != nil {
			log.Print("partmatch: could not join parts")
		}
	}
	return decided
}

// batches splits the listings into model calls of at most maxListings titles.
// All go in one call when they fit. Otherwise the listings whose titles leave
// a pair open come first, those that may be one product side by side, then
// those without a twin; only the former are worth more than one call.
func batches(listings []shop.Listing, ids map[shop.Ref]int64, pairs []postgres.MatchPair, known, likely map[postgres.MatchPair]bool) [][]shop.Listing {
	open, twin := false, map[shop.Ref]bool{}
	near := map[shop.Ref][]shop.Ref{}
	for _, p := range pairs {
		same, ok := known[p]
		open = open || !ok
		if same {
			twin[p.A], twin[p.B] = true, true
		}
		if !ok && likely[p] {
			near[p.A], near[p.B] = append(near[p.A], p.B), append(near[p.B], p.A)
		}
	}
	if !open {
		return nil
	}
	if len(listings) <= maxListings {
		return [][]shop.Listing{listings}
	}
	for i, a := range listings {
		for _, b := range listings[i+1:] {
			if a.Ref.Shop != b.Ref.Shop && ids[a.Ref] == ids[b.Ref] {
				twin[a.Ref], twin[b.Ref] = true, true
			}
		}
	}
	byRef := make(map[shop.Ref]shop.Listing, len(listings))
	for _, l := range listings {
		byRef[l.Ref] = l
	}
	var order []shop.Listing
	placed := map[shop.Ref]bool{}
	var place func(ref shop.Ref)
	place = func(ref shop.Ref) {
		if placed[ref] {
			return
		}
		placed[ref] = true
		order = append(order, byRef[ref])
		for _, next := range near[ref] {
			place(next)
		}
	}
	for _, l := range listings {
		if len(near[l.Ref]) > 0 {
			place(l.Ref)
		}
	}
	needed := len(order)
	for _, want := range []bool{false, true} {
		for _, l := range listings {
			if twin[l.Ref] == want {
				place(l.Ref)
			}
		}
	}
	var out [][]shop.Listing
	for at := 0; at < max(needed, 1) && len(out) < maxCalls; at += maxListings {
		out = append(out, order[at:min(at+maxListings, len(order))])
	}
	return out
}

// ask has the model group the listings and returns a verdict for every
// cross-shop pair without a stored one, after saving them.
func (m *Matcher) ask(ctx context.Context, category builder.Category, listings []shop.Listing, ids map[shop.Ref]int64, known map[postgres.MatchPair]bool) map[postgres.MatchPair]bool {
	if m.backedOff() { // Hedged asks the daily budget before each call
		return nil
	}
	// A stalled call gets a twin; the time limit counts from when a call has a relay slot.
	reply, err := llm.Hedged(ctx, m.o.Chat.Chat, Prompt(category, listings),
		llm.Hedge{Timeout: m.o.Timeout, Delay: m.o.HedgeDelay, Tries: maxTries, Allow: m.o.Allow})
	if err != nil {
		log.Printf("partmatch: %s match failed: %v", category, err)
		m.fail()
		return nil
	}
	groups, err := Parse(reply, len(listings))
	if err != nil {
		log.Printf("partmatch: %s match unreadable: %v", category, err)
		return nil
	}
	group := make([]int, len(listings)) // 0: no twin
	for g, members := range groups {
		for _, i := range members {
			group[i] = g + 1
		}
	}
	out := map[postgres.MatchPair]bool{}
	for i := range listings {
		for j := i + 1; j < len(listings); j++ {
			a, b := listings[i].Ref, listings[j].Ref
			if a.Shop == b.Shop || ids[a] == ids[b] {
				continue
			}
			p := postgres.OrderedPair(a, b)
			if _, ok := known[p]; ok {
				continue
			}
			out[p] = group[i] != 0 && group[i] == group[j]
		}
	}
	if err := m.o.Store.SaveListingMatches(ctx, out); err != nil {
		log.Print("partmatch: could not save verdicts")
	}
	return out
}

func (m *Matcher) backedOff() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.failed.IsZero() && m.o.Now().Sub(m.failed) < m.o.Backoff
}

func (m *Matcher) fail() {
	m.mu.Lock()
	m.failed = m.o.Now()
	m.mu.Unlock()
}

// crossPairs lists each pair of listings from different shops that sit in
// different parts, in stored order.
func crossPairs(listings []shop.Listing, ids map[shop.Ref]int64) []postgres.MatchPair {
	var out []postgres.MatchPair
	for i := range listings {
		for j := i + 1; j < len(listings); j++ {
			a, b := listings[i].Ref, listings[j].Ref
			if a.Shop != b.Shop && ids[a] != ids[b] {
				out = append(out, postgres.OrderedPair(a, b))
			}
		}
	}
	return out
}

func dedupe(listings []shop.Listing) []shop.Listing {
	seen := map[shop.Ref]bool{}
	var out []shop.Listing
	for _, l := range listings {
		if !l.Ref.IsZero() && !seen[l.Ref] {
			seen[l.Ref] = true
			out = append(out, l)
		}
	}
	return out
}

// Step is the system prompt's first line, which names the request.
const Step = "Step: match"

// Prompt asks which numbered titles, from several shops, are the same product.
func Prompt(category builder.Category, listings []shop.Listing) []llm.Message {
	var sys strings.Builder
	sys.WriteString(Step + "\n")
	sys.WriteString("You compare products from several online shops for a desktop PC builder. Titles are often Persian, with the maker's model name in Latin letters.\n")
	fmt.Fprintf(&sys, "All of them are in the category %q. Group the titles that name exactly the same product: the same maker, the same model and the same variant.\n", category)
	sys.WriteString("A different capacity or size, memory type, generation, tier suffix (Ti, XT, Super, X, F, KF, OC, EVO, Pro, Plus) or pack count is a different product. ")
	sys.WriteString("Ignore colour: the same model in black and in white, or with a colour named in one title only, is the same product. WD Blue, Green, Red and Black are drive lines, not colours, and are different products. ")
	sys.WriteString("Shops word titles differently and drop words like card, GDDR6 or Edition; that is the same product. A box (BOX) and a tray (TRAY) CPU are different products.\n")
	sys.WriteString("One shop may list a product several times: put every title of it, from all shops, in one group. ")
	sys.WriteString("A title that leaves out a detail another one gives (wattage, voltage, PCIe or M.2, LGA socket) still matches when the model is the same. ")
	sys.WriteString("Laptop (SO-DIMM) and desktop memory are different products, and so are one stick and a dual-channel kit, and a used (استوک, Open Box) and a new item. ")
	sys.WriteString("A motherboard named with D4 or DDR4 is not the one named without it; for Intel 600 series and newer the name without it is the DDR5 board.\n")
	sys.WriteString("When you are not sure, leave the title out; a missed match is better than a wrong one.\n")
	sys.WriteString(`Reply with JSON only: {"groups":[[1,5],[2,7]]}, each inner list the numbers of titles that are one product. Use [] when none match.`)
	var user strings.Builder
	for i, l := range listings {
		title := l.Title
		if l.TitleEn != "" && l.TitleEn != l.Title {
			title += " / " + l.TitleEn
		}
		fmt.Fprintf(&user, "%d. [%s] %s\n", i+1, l.Ref.Shop, truncate(title, maxTitleRunes))
	}
	return []llm.Message{{Role: "system", Content: sys.String()}, {Role: "user", Content: user.String()}}
}

// Parse reads the model's reply into groups of 0-based listing indexes: the
// first JSON object in the reply, its "groups" lists of 1-based numbers.
// Numbers out of range are ignored, a listing joins only its first group,
// and groups of fewer than two listings are dropped.
func Parse(reply string, n int) ([][]int, error) {
	start, end := strings.Index(reply, "{"), strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return nil, fmt.Errorf("reply holds no JSON object")
	}
	var obj struct {
		Groups [][]json.Number `json:"groups"`
	}
	dec := json.NewDecoder(strings.NewReader(reply[start : end+1]))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return nil, fmt.Errorf("reply is not usable JSON: %w", err)
	}
	used := make([]bool, n)
	var out [][]int
	for _, g := range obj.Groups {
		var members []int
		for _, num := range g {
			i, err := num.Int64()
			if err == nil && i >= 1 && int(i) <= n && !used[i-1] {
				used[i-1] = true
				members = append(members, int(i)-1)
			}
		}
		if len(members) >= 2 {
			out = append(out, members)
		}
	}
	return out, nil
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
