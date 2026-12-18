// Package partcheck asks a language model whether shop search results are
// the part a slot was searched for, before any of them is stored as a part.
// A search for a storage drive also returns phone screens and laptops; Go
// title rules cannot list every such item, so the model reads the titles
// once and its verdict is kept per listing.
package partcheck

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// Chatter sends chat messages to a language model.
type Chatter interface {
	Chat(ctx context.Context, messages []llm.Message) (string, error)
}

// Store keeps verdicts per listing and category.
type Store interface {
	ListingVerdicts(ctx context.Context, category builder.Category, refs []shop.Ref) (map[shop.Ref]bool, error)
	SaveListingVerdicts(ctx context.Context, category builder.Category, verdicts map[shop.Ref]bool) error
}

// Options configures a Checker.
type Options struct {
	Chat    Chatter
	Store   Store         // optional: without it every search asks the model
	Allow   func() bool   // optional: the daily AI budget
	Timeout time.Duration // per call, default 15s
	// HedgeDelay is how long a call may go unanswered before a second one
	// starts beside it (default 5s): the relay stalls on some requests that
	// it answers in seconds when sent again.
	HedgeDelay time.Duration
}

// Checker filters search results by an AI verdict.
type Checker struct{ o Options }

// New builds a Checker.
func New(o Options) *Checker {
	if o.Timeout <= 0 {
		o.Timeout = 15 * time.Second
	}
	if o.HedgeDelay <= 0 {
		o.HedgeDelay = 5 * time.Second
	}
	if o.Allow == nil {
		o.Allow = func() bool { return true }
	}
	return &Checker{o: o}
}

// maxBatch bounds the titles of one model call; larger lists take more calls.
const maxBatch = 40

const maxTitleRunes = 160

// maxTries bounds the calls made for one batch.
const maxTries = 3

// Filter splits listings, in their order, into those that are the
// category's part and those that could not be checked (the model failed or
// the budget said no); listings that are not the part are dropped. Stored
// verdicts are reused; the rest are asked of the model and saved.
func (c *Checker) Filter(ctx context.Context, category builder.Category, listings []shop.Listing) (kept, unchecked []shop.Listing) {
	if len(listings) == 0 {
		return nil, nil
	}
	refs := make([]shop.Ref, 0, len(listings))
	for _, l := range listings {
		refs = append(refs, l.Ref)
	}
	verdicts := map[shop.Ref]bool{}
	if c.o.Store != nil {
		stored, err := c.o.Store.ListingVerdicts(ctx, category, refs)
		if err != nil {
			log.Print("partcheck: could not load verdicts")
		}
		for ref, ok := range stored {
			verdicts[ref] = ok
		}
	}
	var unknown []shop.Listing
	seen := map[shop.Ref]bool{}
	for _, l := range listings {
		if _, ok := verdicts[l.Ref]; !ok && !seen[l.Ref] {
			seen[l.Ref] = true
			unknown = append(unknown, l)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for batch := range slices.Chunk(unknown, maxBatch) {
		wg.Go(func() {
			got, err := c.ask(ctx, category, batch)
			if err != nil {
				log.Printf("partcheck: %s check failed: %v", category, err)
				return
			}
			mu.Lock()
			maps.Copy(verdicts, got)
			mu.Unlock()
			if c.o.Store != nil {
				if err := c.o.Store.SaveListingVerdicts(ctx, category, got); err != nil {
					log.Print("partcheck: could not save verdicts")
				}
			}
		})
	}
	wg.Wait()
	for _, l := range listings {
		ok, checked := verdicts[l.Ref]
		switch {
		case !checked:
			unchecked = append(unchecked, l)
		case ok:
			kept = append(kept, l)
		}
	}
	return kept, unchecked
}

func (c *Checker) ask(ctx context.Context, category builder.Category, batch []shop.Listing) (map[shop.Ref]bool, error) {
	reply, err := c.chat(ctx, Prompt(category, batch))
	if err != nil {
		return nil, err
	}
	match, err := Parse(reply, len(batch))
	if err != nil {
		return nil, err
	}
	out := make(map[shop.Ref]bool, len(batch))
	for i, l := range batch {
		out[l.Ref] = match[i]
	}
	return out, nil
}

// chat sends the messages, and again, up to maxTries times, while a call
// stalls or fails; the first answer wins. Each call takes from the AI budget.
func (c *Checker) chat(ctx context.Context, msgs []llm.Message) (string, error) {
	if !c.o.Allow() {
		return "", fmt.Errorf("ai budget used")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type outcome struct {
		reply string
		err   error
	}
	results := make(chan outcome, maxTries)
	started := make(chan struct{}, maxTries)
	launch := func() {
		go func() {
			// The time limit and the hedge count from when the call has a
			// slot: waiting behind other calls is not a stall.
			held, release, err := llm.Hold(ctx)
			if err != nil {
				results <- outcome{"", err}
				return
			}
			defer release()
			started <- struct{}{}
			callCtx, done := context.WithTimeout(held, c.o.Timeout)
			defer done()
			reply, err := c.o.Chat.Chat(callCtx, msgs)
			results <- outcome{reply, err}
		}()
	}
	launch()
	running, tries := 1, 1
	again := func() {
		if tries < maxTries && ctx.Err() == nil && c.o.Allow() {
			launch()
			running++
		}
		tries++
	}
	// hedge runs only while the newest call is out: a call still waiting for
	// a slot gets no twin, which would only wait beside it.
	var hedge <-chan time.Time
	var failure error
	for running > 0 {
		select {
		case <-started:
			hedge = time.After(c.o.HedgeDelay)
		case <-hedge:
			hedge = nil
			again()
		case out := <-results:
			running--
			if out.err == nil {
				return out.reply, nil
			}
			failure = out.err
			again()
		}
	}
	return "", failure
}

// what says, per category, what a listing must be and what it must not be.
var what = map[builder.Category]string{
	builder.CPU: "a desktop CPU (processor) sold on its own, boxed or tray. " +
		"Not a laptop, mini PC, all-in-one, desktop computer or motherboard bundle that contains a CPU, and not a CPU cooler.",
	builder.Motherboard: "a desktop motherboard (mainboard) sold on its own. " +
		"Not a laptop or phone board, not a CPU+motherboard bundle, not a mini PC.",
	builder.Memory: "a desktop RAM module or kit (DIMM, DDR4 or DDR5). " +
		"Not laptop SO-DIMM memory, not a memory card, USB flash drive, SSD or phone.",
	builder.Storage: "an internal drive for a desktop PC: an SSD (M.2 NVMe, M.2 SATA or 2.5 inch SATA) or an internal hard disk. " +
		"Not an external or portable drive, USB flash drive, memory card, enclosure, adapter, phone or laptop, " +
		"and not a spare part such as a phone/laptop screen, LCD, touch panel or battery.",
	builder.Graphics: "a desktop graphics card (GPU) sold on its own. " +
		"Not a laptop, desktop computer, mini PC, external GPU dock, capture card, riser cable or GPU bracket.",
	builder.Power: "an internal power supply unit (PSU) for a desktop PC case (ATX or SFX). " +
		"Not a laptop charger, adapter, UPS, power bank, power strip or cable.",
	builder.Cooler: "a CPU cooler for a desktop PC (air tower or AIO liquid cooler). " +
		"Not case fans alone, thermal paste, a laptop cooling pad, or a GPU cooler.",
	builder.Case: "a desktop PC case (computer chassis). " +
		"Not a phone case or cover, laptop bag, server rack, or a complete desktop computer.",
}

// Step is the system prompt's first line, which names the request.
const Step = "Step: check"

// Prompt asks which numbered titles are the category's part.
func Prompt(category builder.Category, batch []shop.Listing) []llm.Message {
	var sys strings.Builder
	sys.WriteString(Step + "\n")
	sys.WriteString("You sort an online shop's search results for a desktop PC builder. Titles are often Persian.\n")
	fmt.Fprintf(&sys, "A matching product is %s\n", what[category])
	sys.WriteString("Judge each title on its own. When a title is unclear but plausibly the part, count it as matching.\n")
	sys.WriteString(`Reply with JSON only: {"match":[the numbers of the matching titles]}. Use [] when none match.`)
	var user strings.Builder
	for i, l := range batch {
		title := l.Title
		if l.TitleEn != "" && l.TitleEn != l.Title {
			title += " / " + l.TitleEn
		}
		fmt.Fprintf(&user, "%d. %s\n", i+1, truncate(title, maxTitleRunes))
	}
	return []llm.Message{{Role: "system", Content: sys.String()}, {Role: "user", Content: user.String()}}
}

// Parse reads the model's reply into one verdict per title: the first JSON
// object in the reply, its "match" list of 1-based numbers. Numbers out of
// range are ignored.
func Parse(reply string, n int) ([]bool, error) {
	start := strings.Index(reply, "{")
	end := strings.LastIndex(reply, "}")
	if start < 0 || end < start {
		return nil, fmt.Errorf("reply holds no JSON object")
	}
	var obj struct {
		Match []json.Number `json:"match"`
	}
	dec := json.NewDecoder(strings.NewReader(reply[start : end+1]))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return nil, fmt.Errorf("reply is not usable JSON: %w", err)
	}
	out := make([]bool, n)
	for _, num := range obj.Match {
		i, err := num.Int64()
		if err == nil && i >= 1 && int(i) <= n {
			out[i-1] = true
		}
	}
	return out, nil
}

func truncate(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n])
}
