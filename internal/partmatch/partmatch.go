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
	// Two colours are two products, whatever the titles or the model say.
	colours := make(map[shop.Ref][]string, len(stored))
	for _, l := range stored {
		colours[l.Ref] = partkey.Colours(l.Title, l.TitleEn)
	}
	for _, p := range pairs {
		if partkey.ColoursDiffer(colours[p.A], colours[p.B]) {
			known[p] = false
		}
	}
	// The same title is the same product: joined at once, whatever the model
	// said or whether it can be asked.
	titles := make(map[shop.Ref]string, len(stored))
	for _, l := range stored {
		titles[l.Ref] = l.Title
	}
	same := map[postgres.MatchPair]bool{}
	for _, p := range pairs {
		if partkey.SameTitle(titles[p.A], titles[p.B]) && !partkey.ColoursDiffer(colours[p.A], colours[p.B]) {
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
	var unknown bool
	for _, p := range pairs {
		if _, ok := known[p]; !ok {
			unknown = true
			break
		}
	}
	if unknown && !m.o.StoredOnly {
		if got := m.ask(ctx, category, openFirst(stored, ids, same), ids, known); got != nil {
			for p, same := range got {
				known[p] = same
			}
		}
	}
	decided = true
	for _, p := range pairs {
		match, ok := known[p]
		if !ok {
			decided = false
		}
		if !match || same[p] {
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

// openFirst puts the listings that have no twin in another shop yet before
// those that have one: a call reads only maxListings titles, and what a search
// found in the other shops comes last.
func openFirst(listings []shop.Listing, ids map[shop.Ref]int64, same map[postgres.MatchPair]bool) []shop.Listing {
	if len(listings) <= maxListings {
		return listings
	}
	twin := map[shop.Ref]bool{}
	for p := range same {
		twin[p.A], twin[p.B] = true, true
	}
	for i, a := range listings {
		for _, b := range listings[i+1:] {
			if a.Ref.Shop != b.Ref.Shop && ids[a.Ref] == ids[b.Ref] {
				twin[a.Ref], twin[b.Ref] = true, true
			}
		}
	}
	out := make([]shop.Listing, 0, len(listings))
	for _, want := range []bool{false, true} {
		for _, l := range listings {
			if twin[l.Ref] == want {
				out = append(out, l)
			}
		}
	}
	return out
}

// ask has the model group the listings and returns a verdict for every
// cross-shop pair without a stored one, after saving them.
func (m *Matcher) ask(ctx context.Context, category builder.Category, listings []shop.Listing, ids map[shop.Ref]int64, known map[postgres.MatchPair]bool) map[postgres.MatchPair]bool {
	if !m.o.Allow() || m.backedOff() {
		return nil
	}
	if len(listings) > maxListings {
		listings = listings[:maxListings]
	}
	callCtx, cancel := context.WithTimeout(ctx, m.o.Timeout)
	defer cancel()
	reply, err := m.o.Chat.Chat(callCtx, Prompt(category, listings))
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
		if mixesColours(listings, members) {
			// The model cannot have read these well; a title without a colour
			// would otherwise join the black one to the white one.
			continue
		}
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

func mixesColours(listings []shop.Listing, members []int) bool {
	for i, a := range members {
		for _, b := range members[i+1:] {
			if partkey.ColoursDiffer(partkey.Colours(listings[a].Title, listings[a].TitleEn), partkey.Colours(listings[b].Title, listings[b].TitleEn)) {
				return true
			}
		}
	}
	return false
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
	sys.WriteString("A different capacity or size, memory type, generation, tier suffix (Ti, XT, Super, X, F, KF, OC, EVO, Pro, Plus), colour of a model that is sold as a separate product, or pack count is a different product. ")
	sys.WriteString("Shops word titles differently and drop words like card, GDDR6 or Edition; that is the same product. A box (BOX) and a tray (TRAY) CPU are different products.\n")
	sys.WriteString("Only group titles from different shops. When you are not sure, leave the title out; a missed match is better than a wrong one.\n")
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
