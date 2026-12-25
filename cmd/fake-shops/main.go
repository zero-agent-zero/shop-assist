// Command fake-shops serves Digikala's search and product endpoints from
// the client's test fixtures (and, on -technolife-addr, a Technolife with a
// few listings, see technolife.go; washing machines are in appliances.go), for end-to-end tests. It is never part of the
// runtime image.
//
//	go run ./cmd/fake-shops -addr :8081 -data internal/shop/digikala/testdata -pages cmd/fake-shops/pages
//
// A search whose query names a part category the interview searches for (see
// searchWords) returns search_<category>.json; every other search returns
// search.json. A second page of results is empty, except for lazyListSearch. /product/v1/products/{id}/ returns the product*.json fixture with that
// id, or a product from a search_<category>.json fixture, 404 for unknown ids
// and 500 for id 999, so failures can be tested.
//
// GET /pages/{name} serves fake manufacturer pages from -pages, and
// GET /w/api.php fakes Wikipedia's search and parse API.
//
// It also fakes an OpenAI-compatible relay at POST /openai/v1/chat/completions.
// It answers 401 unless the bearer token equals -llm-key. The reply depends on
// the system message:
//   - "Step: pick": the first candidate of each category, the next two as
//     alternatives.
//   - "Step: build": the same picks, or a scripted tool loop for the repair fixture.
//   - "Step: verify": for the RTX 4060 card, a fetch_spec_page tool call to
//     /pages/rtx4060.html and then a report confirming it; not_found otherwise.
//   - "Step: match": no two listings are the same product.
//   - "Step: hunt": finds nothing in the other shop.
//   - "Step: check": every search result is the part except titles that
//     name a phone, laptop or screen.
//   - a "Category: <id>" spec read: interview fixture products get specs that
//     fit together. Others: cpu (after 1 s) and motherboard (after 1.5 s) get
//     specs, memory a mismatch, graphics an HTTP 500 and anything else an
//     empty match.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const failingID = 999

var categoryLine = regexp.MustCompile(`(?m)^Category: (\w+)\s*$`)

// searchWords routes interview searches to search_<category>.json, first
// match wins: the cooler's query also contains the CPU's word.
var searchWords = []struct{ word, category string }{
	{"هارد", "hdd"},
	{"خنک کننده", "cooler"},
	{"کارت گرافیک", "graphics"},
	{"RTX", "graphics"},
	{"پردازنده", "cpu"},
	{"مادربرد", "motherboard"},
	{"رم کامپیوتر", "memory"},
	{"اس اس دی", "storage"},
	{"پاور", "power"},
	{"کیس", "case"},
}

// interviewSpecs is the spec read for every product of search_<category>.json,
// unless the product carries its own "fake_specs". Together they pass every
// compatibility check: AM5, DDR5, ATX, up to 4 RAM sticks on 4 slots, one
// NVMe drive (and a hard disk) on 2 M.2 slots, and 650 W for an estimated
// 283 W; the CPUs have integrated graphics, so a build without a graphics card
// passes too. search_hdd.json holds hard disks; drives are never read.
var interviewSpecs = map[string]string{
	"case":        `{"matchesCategory": true, "formFactors": ["ATX", "MATX", "ITX"]}`,
	"motherboard": `{"matchesCategory": true, "socket": "AM5", "memory": "DDR5", "formFactor": "ATX", "memorySlots": 4, "m2Slots": 2}`,
	"cpu":         `{"matchesCategory": true, "socket": "AM5", "powerWatts": 88, "integratedGraphics": true}`,
	"cooler":      `{"matchesCategory": true, "sockets": ["AM5", "AM4", "LGA1700"]}`,
	"memory":      `{"matchesCategory": true, "memory": "DDR5", "stickGB": 16, "sticks": 2}`,
	"storage":     `{"matchesCategory": true, "driveType": "NVME", "capacityGB": 1000}`,
	"hdd":         `{"matchesCategory": true, "driveType": "HDD", "capacityGB": 2000}`,
	"graphics":    `{"matchesCategory": true, "powerWatts": 115}`,
	"power":       `{"matchesCategory": true, "wattage": 650}`,
}

// The graphics card the fake verifier confirms, and the page it reads.
const (
	verifiedTitle = "RTX 4060 OC"
	verifiedPage  = "http://fake-shops:8081/pages/rtx4060.html"
	webSourcePage = "https://fake-shops/pages/rtx4060.html"
)

type relayStats struct {
	SpecReads         map[string]int `json:"specReads"`
	Picks             int            `json:"picks"`
	AgentTurns        int            `json:"agentTurns"`
	MismatchChecks    int            `json:"mismatchChecks"`
	CompletedSearches int            `json:"completedSearches"`
	WebReads          int            `json:"webReads"`
}

type fixtures struct {
	search      []byte
	searches    map[string][]byte // category → search_<category>.json
	products    map[int64][]byte
	interview   map[string]string // English product title → category
	ownSpecs    map[string]string // English product title → its own spec read
	pages       string
	wikiArticle string

	statsMu           sync.Mutex
	specReads         map[string]int
	interviewReads    map[string]int
	picks             int
	agentTurns        int
	mismatchChecks    int
	completedSearches int
	webReads          int
}

func main() {
	addr := flag.String("addr", ":8081", "listen address")
	technolifeAddr := flag.String("technolife-addr", ":8082", "listen address of the fake Technolife")
	data := flag.String("data", "internal/shop/digikala/testdata", "fixture directory")
	pages := flag.String("pages", "cmd/fake-shops/pages", "fake manufacturer and Wikipedia pages")
	llmKey := flag.String("llm-key", "test-only-key", "bearer token the fake LLM accepts")
	flag.Parse()

	f, err := load(*data)
	if err != nil {
		log.Fatal(err)
	}
	f.pages = *pages
	installAppliances(f.products)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /discovery/api/v2/search", func(w http.ResponseWriter, r *http.Request) {
		query, page := r.URL.Query().Get("q"), max(1, atoi(r.URL.Query().Get("page")))
		switch {
		case page == 1 && applianceWord(query) != "":
			writeJSON(w, applianceSearch(query))
		case strings.Contains(query, lazyListSearch):
			writeJSON(w, lazyListPage(page))
		case page == 1 && strings.Contains(strings.ToLower(query), whiteCaseSearch):
			writeJSON(w, oneCasePage(17807892, "کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C WHITE", 279_900_000))
		case page == 1 && (strings.Contains(strings.ToLower(query), soldOutCase) || strings.Contains(query, soldOutCaseSearch)):
			writeJSON(w, oneCasePage(17807893, "کیس کامپیوتر فاطر مدل FG-530", 61_000_000))
		case page > 1: // every fixture is one page long
			writeJSON(w, []byte(`{"status":200,"data":{"widgets":[]}}`))
		default:
			writeJSON(w, f.searchFor(query))
		}
	})
	mux.HandleFunc("GET /product/v1/products/{id}/", func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		switch {
		case err != nil:
			http.NotFound(w, r)
		case id == failingID:
			http.Error(w, "internal error", http.StatusInternalServerError)
		case f.products[id] != nil:
			writeJSON(w, f.products[id])
		default:
			http.NotFound(w, r)
		}
	})
	mux.HandleFunc("GET /pages/{name}", f.page)
	mux.HandleFunc("GET /w/api.php", f.wikipedia)
	mux.HandleFunc("POST /openai/v1/chat/completions", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+*llmKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		var req chatRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		message, ok := f.reply(req)
		if !ok {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		reply, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": message}}})
		writeJSON(w, reply)
	})
	mux.HandleFunc("POST /openai/v1/responses", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+*llmKey {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		f.respond(w, r)
	})
	mux.HandleFunc("GET /openai/_stats", f.getStats)
	mux.HandleFunc("POST /openai/_stats/reset", func(w http.ResponseWriter, _ *http.Request) {
		f.resetStats()
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	technolife := &http.Server{Addr: *technolifeAddr, Handler: serveTechnolife(), ReadHeaderTimeout: 5 * time.Second}
	go func() { log.Fatal(technolife.ListenAndServe()) }()
	log.Printf("fake-shops listening on %s with %d products", *addr, len(f.products))
	server := &http.Server{Addr: *addr, Handler: logRequests(mux), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

// load reads search.json, every search_<category>.json and every
// product*.json fixture. Products of the category searches are served as
// products too, unless an explicit product fixture supplies their spec table.
func load(dir string) (*fixtures, error) {
	f := &fixtures{searches: map[string][]byte{}, products: map[int64][]byte{}, interview: map[string]string{}, ownSpecs: map[string]string{}}
	f.resetStats()
	var err error
	if f.search, err = os.ReadFile(filepath.Join(dir, "search.json")); err != nil {
		return nil, err
	}
	files, err := filepath.Glob(filepath.Join(dir, "product*.json"))
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		body, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var fixture struct {
			Data struct {
				Product struct {
					ID int64 `json:"id"`
				} `json:"product"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &fixture); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		if fixture.Data.Product.ID > 0 {
			f.products[fixture.Data.Product.ID] = body
		}
	}
	for category := range interviewSpecs {
		file := filepath.Join(dir, "search_"+category+".json")
		body, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}
		var fixture struct {
			Data struct {
				Widgets []struct {
					Data struct {
						Widgets []struct {
							Type string          `json:"type"`
							Data json.RawMessage `json:"data"`
						} `json:"widgets"`
					} `json:"data"`
				} `json:"widgets"`
			} `json:"data"`
		}
		if err := json.Unmarshal(body, &fixture); err != nil {
			return nil, fmt.Errorf("%s: %w", file, err)
		}
		f.searches[category] = body
		var listed []json.RawMessage
		for _, w := range fixture.Data.Widgets {
			for _, iw := range w.Data.Widgets {
				if iw.Type == "product" {
					listed = append(listed, iw.Data)
				}
			}
		}
		for _, raw := range listed {
			var p struct {
				ID        int64           `json:"id"`
				TitleEn   string          `json:"title_en"`
				FakeSpecs json.RawMessage `json:"fake_specs"`
			}
			if err := json.Unmarshal(raw, &p); err != nil || p.ID <= 0 || p.TitleEn == "" {
				return nil, fmt.Errorf("%s: a product needs an id and an English title", file)
			}
			if f.products[p.ID] == nil {
				f.products[p.ID], _ = json.Marshal(map[string]any{"status": 200, "data": map[string]any{"product": raw}})
			}
			f.interview[p.TitleEn] = category
			if len(p.FakeSpecs) > 0 {
				f.ownSpecs[p.TitleEn] = string(p.FakeSpecs)
			}
		}
	}
	if err := f.installAgentSearches(); err != nil {
		return nil, err
	}
	return f, nil
}

// whiteCaseSearch finds one white case, which the fake Technolife sells under
// a title that names no colour.
const whiteCaseSearch = "starker air"

// soldOutCase is a case the fake Technolife is out of. It is found there by its
// name only, while Digikala also finds it for soldOutCaseSearch.
const (
	soldOutCase       = "fg-530"
	soldOutCaseSearch = "sold-out-there"
)

// oneCasePage is a search that finds one case; the price is in rials.
func oneCasePage(id int, title string, price int) []byte {
	body, _ := json.Marshal(map[string]any{"status": 200, "data": map[string]any{"widgets": []any{
		map[string]any{"type": "vertical_product_listing", "data": map[string]any{"total_hits": 1, "widgets": []any{
			map[string]any{"type": "product", "data": map[string]any{
				"id": id, "title_fa": title, "status": "marketable",
				"url":             map[string]any{"uri": fmt.Sprintf("/product/dkp-%d/", id)},
				"default_variant": map[string]any{"price": map[string]any{"selling_price": price}},
			}},
		}}},
	}}})
	return body
}

// lazyListSearch is a search word with two pages of results: 20 cases, then 5.
const lazyListSearch = "lazy-list"

func lazyListPage(page int) []byte {
	const perPage, total = 20, 25
	items := []any{}
	for n := (page-1)*perPage + 1; n <= min(page*perPage, total); n++ {
		id := 50000000 + n
		items = append(items, map[string]any{"type": "product", "data": map[string]any{
			"id": id, "title_fa": fmt.Sprintf("کیس آزمایشی شماره %d مدل LZ-%d", n, 100+n), "status": "marketable",
			"url":             map[string]any{"uri": fmt.Sprintf("/product/dkp-%d/", id)},
			"default_variant": map[string]any{"price": map[string]any{"selling_price": 10_000_000 + n*100_000}},
		}})
	}
	body, _ := json.Marshal(map[string]any{"status": 200, "data": map[string]any{"widgets": []any{
		map[string]any{"type": "vertical_product_listing", "data": map[string]any{"total_hits": total, "widgets": items}},
	}}})
	return body
}

// atoi reads a number from a query string; anything else is 0.
func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func (f *fixtures) searchFor(query string) []byte {
	switch {
	case strings.Contains(query, agentSearchQuery) && f.searches["agent_replacement"] != nil:
		return f.searches["agent_replacement"]
	case query == "پردازنده" && f.searches["agent_cpu"] != nil:
		return f.searches["agent_cpu"]
	case query == "مادربرد ام اس آی" && f.searches["agent_motherboard"] != nil:
		return f.searches["agent_motherboard"]
	}
	for _, s := range searchWords {
		if strings.Contains(query, s.word) {
			return f.searches[s.category]
		}
	}
	return f.search
}

// page serves a fake manufacturer page as HTML.
func (f *fixtures) page(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !strings.HasSuffix(name, ".html") || strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		http.NotFound(w, r)
		return
	}
	body, err := os.ReadFile(filepath.Join(f.pages, name))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write(body)
}

// wikipedia fakes MediaWiki's search (list=search) and parse
// (formatversion=2) API with one article.
func (f *fixtures) wikipedia(w http.ResponseWriter, r *http.Request) {
	const article = "GeForce 40 series"
	q := r.URL.Query()
	var out any
	switch {
	case q.Get("action") == "query" && q.Get("list") == "search":
		hits := []any{}
		if strings.Contains(strings.ToLower(q.Get("srsearch")), "geforce") || strings.Contains(q.Get("srsearch"), "RTX") {
			hits = append(hits, map[string]string{"title": article})
		}
		out = map[string]any{"query": map[string]any{"search": hits}}
	case q.Get("action") == "parse" && q.Get("page") == article:
		body, err := os.ReadFile(filepath.Join(f.pages, "wikipedia-geforce-40-series.html"))
		if err != nil {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		out = map[string]any{"parse": map[string]string{"title": article, "text": string(body)}}
	default:
		out = map[string]any{"error": map[string]string{"code": "missingtitle", "info": "The page you specified doesn't exist."}}
	}
	body, _ := json.Marshal(out)
	writeJSON(w, body)
}

type chatRequest struct {
	Messages []struct {
		Role       string `json:"role"`
		Content    string `json:"content"`
		ToolCallID string `json:"tool_call_id"`
	} `json:"messages"`
}

func (req chatRequest) system() string {
	for _, m := range req.Messages {
		if m.Role == "system" {
			return m.Content
		}
	}
	return ""
}

// firstUser is the first user message.
func (req chatRequest) firstUser() string {
	for _, m := range req.Messages {
		if m.Role == "user" {
			return m.Content
		}
	}
	return ""
}

func assistant(content string) map[string]any {
	return map[string]any{"role": "assistant", "content": content}
}

// reply answers one relay request; false means answer HTTP 500.
func (f *fixtures) reply(req chatRequest) (map[string]any, bool) {
	system := req.system()
	step, _, _ := strings.Cut(system, "\n")
	switch step {
	case "Step: pick":
		f.statsMu.Lock()
		f.picks++
		f.statsMu.Unlock()
		return assistant(pickReply(req.firstUser())), true
	case "Step: build":
		f.statsMu.Lock()
		if len(req.Messages) == 2 {
			f.picks++
		}
		f.agentTurns++
		f.statsMu.Unlock()
		return f.agentReply(req)
	case "Step: verify":
		return verifyReply(req), true
	case "Step: check":
		return assistant(checkReply(req.firstUser())), true
	case "Step: match":
		// The fake model finds no twins; the shops' fixtures already agree by title key.
		return assistant(`{"groups":[]}`), true
	case "Step: home set":
		return assistant(setReply(req.firstUser())), true
	case "Step: hunt":
		return assistant(`{"same":[]}`), true
	}
	category := ""
	if match := categoryLine.FindStringSubmatch(system); match != nil {
		category = match[1]
	}
	content, interview := f.interviewRead(category, req.firstUser())
	if category != "" {
		f.statsMu.Lock()
		f.specReads[category]++
		if interview {
			f.interviewReads[category]++
		}
		f.statsMu.Unlock()
	}
	if interview {
		return assistant(content), true
	}
	switch category {
	case "cpu":
		time.Sleep(time.Second)
		return assistant("The CPU uses socket AM5.\n```json\n{\"matchesCategory\": true, \"socket\": \"AM5\", \"powerWatts\": 88}\n```"), true
	case "motherboard":
		time.Sleep(1500 * time.Millisecond)
		return assistant(`{"matchesCategory": true, "socket": "AM5", "memory": "DDR5", "formFactor": "ATX"}`), true
	case "memory":
		return assistant(`{"matchesCategory": false, "memory": null}`), true
	case "graphics":
		return nil, false
	}
	return assistant(`{"matchesCategory": true}`), true
}

// notParts are title words the fake check treats as not a PC part.
var notParts = []string{"گوشی", "لپ تاپ", "laptop", "lcd", "ال سی دی"}

// checkReply answers a search-result check: every numbered title matches
// unless it names a phone, laptop or screen.
func checkReply(user string) string {
	match := []int{}
	for _, line := range strings.Split(user, "\n") {
		num, title, ok := strings.Cut(line, ". ")
		n, err := strconv.Atoi(num)
		if !ok || err != nil {
			continue
		}
		title = strings.ToLower(title)
		if !slices.ContainsFunc(notParts, func(w string) bool { return strings.Contains(title, w) }) {
			match = append(match, n)
		}
	}
	out, _ := json.Marshal(map[string][]int{"match": match})
	return string(out)
}

func (f *fixtures) getStats(w http.ResponseWriter, r *http.Request) {
	f.statsMu.Lock()
	reads := f.specReads
	// Playwright runs the manual builder in a separate worker against the same fake.
	if r.URL.Query().Get("scope") == "interview" {
		reads = f.interviewReads
	}
	body, _ := json.Marshal(relayStats{
		SpecReads: reads, Picks: f.picks, AgentTurns: f.agentTurns, MismatchChecks: f.mismatchChecks,
		CompletedSearches: f.completedSearches, WebReads: f.webReads,
	})
	f.statsMu.Unlock()
	writeJSON(w, body)
}

func (f *fixtures) resetStats() {
	f.statsMu.Lock()
	defer f.statsMu.Unlock()
	f.specReads = make(map[string]int)
	f.interviewReads = make(map[string]int)
	f.picks = 0
	f.agentTurns = 0
	f.mismatchChecks = 0
	f.completedSearches = 0
	f.webReads = 0
}

// interviewRead answers a spec read of an interview fixture product; the
// user message starts "Product: <Persian title> / <English title>".
func (f *fixtures) interviewRead(category, user string) (string, bool) {
	first, _, _ := strings.Cut(user, "\n")
	_, english, ok := strings.Cut(first, " / ")
	if !ok {
		return "", false
	}
	fixture, ok := f.interview[strings.TrimSpace(english)]
	if !ok {
		return "", false
	}
	if categoryOf(fixture) != category {
		return `{"matchesCategory": false}`, true
	}
	if category == "graphics" && strings.Contains(english, verifiedTitle) {
		return `{"matchesCategory": true, "powerWatts": null}`, true
	}
	if own, ok := f.ownSpecs[strings.TrimSpace(english)]; ok {
		return own, true
	}
	return interviewSpecs[fixture], true
}

// pickReply picks the first (cheapest) candidate of each category and offers
// the next two as alternatives.
func pickReply(user string) string {
	var payload struct {
		Categories map[string]struct {
			Candidates []struct {
				ID string `json:"id"`
			} `json:"candidates"`
		} `json:"categories"`
	}
	_ = json.Unmarshal([]byte(user), &payload)
	picks, why, alternatives := map[string]string{}, map[string]string{}, map[string][]string{}
	for category, list := range payload.Categories {
		if len(list.Candidates) == 0 {
			continue
		}
		picks[category] = list.Candidates[0].ID
		why[category] = "ارزان‌ترین گزینهٔ سازگار"
		for _, c := range list.Candidates[1:min(3, len(list.Candidates))] {
			alternatives[category] = append(alternatives[category], c.ID)
		}
	}
	body, _ := json.Marshal(map[string]any{"picks": picks, "why": why, "alternatives": alternatives})
	return string(body)
}

// verifyReply fetches the RTX 4060 page and then confirms the card and its
// power; every other part is not found.
func verifyReply(req chatRequest) map[string]any {
	if !strings.Contains(req.firstUser(), verifiedTitle) {
		return assistant(`{"identity": "not_found", "fields": {}}`)
	}
	var result string
	for _, m := range req.Messages {
		if m.Role == "tool" {
			result = m.Content
		}
	}
	if result == "" {
		args, _ := json.Marshal(map[string]string{"url": verifiedPage})
		return map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
			"id": "call_1", "type": "function",
			"function": map[string]string{"name": "fetch_spec_page", "arguments": string(args)},
		}}}
	}
	if !strings.HasPrefix(result, "URL: ") {
		return assistant(`{"identity": "not_found", "fields": {}}`)
	}
	report, _ := json.Marshal(map[string]any{
		"identity": "confirmed", "manufacturer": "ASUS", "model": "Dual GeForce RTX 4060 OC 8GB",
		"sourceUrl": verifiedPage,
		"fields":    map[string]any{"powerWatts": map[string]any{"status": "confirmed", "value": 115}},
	})
	return assistant(string(report))
}

func writeJSON(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Write(body)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			log.Printf("%s %s", r.Method, strings.ReplaceAll(r.URL.RequestURI(), "\n", ""))
		}
		next.ServeHTTP(w, r)
	})
}

// categoryOf is the part category of a fixture: hard disks are storage.
func categoryOf(fixture string) string {
	if fixture == "hdd" {
		return "storage"
	}
	return fixture
}
