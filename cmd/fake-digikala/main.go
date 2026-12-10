// Command fake-digikala serves Digikala's search and product endpoints from
// the client's test fixtures, for end-to-end tests. It is never part of the
// runtime image.
//
//	go run ./cmd/fake-digikala -addr :8081 -data internal/digikala/testdata -pages cmd/fake-digikala/pages
//
// A search whose query names a part category the interview searches for (see
// searchWords) returns search_<category>.json; every other search returns
// search.json. /product/v1/products/{id}/ returns the product*.json fixture with that
// id, or a product from a search_<category>.json fixture, 404 for unknown ids
// and 500 for id 999, so failures can be tested.
//
// GET /pages/{name} serves fake manufacturer pages from -pages, and
// GET /w/api.php fakes Wikipedia's search and parse API.
//
// It also fakes an OpenAI-compatible relay at POST /openai/v1/chat/completions.
// It answers 401 unless the bearer token equals -llm-key. The reply depends on
// the system message:
//   - "Step: chat": a question with two budget options when the visitor's last
//     message has no digits (a list without a budget when it may not ask),
//     otherwise a premium gaming shopping list (AMD CPU, Nvidia graphics,
//     power cuts as a priority) with the visitor's budget in millions of tomans.
//   - "Step: match": no catalog part matches.
//   - "Step: pick": the first candidate of each category, the next two as
//     alternatives.
//   - "Step: verify": for the RTX 4060 card, a fetch_spec_page tool call to
//     /pages/rtx4060.html and then a report confirming it; not_found otherwise.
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
	"strconv"
	"strings"
	"time"
)

const failingID = 999

var (
	categoryLine = regexp.MustCompile(`(?m)^Category: (\w+)\s*$`)
	digitRun     = regexp.MustCompile(`[0-9۰-۹]+`)
)

// searchWords routes interview searches to search_<category>.json, first
// match wins: the cooler's query also contains the CPU's word.
var searchWords = []struct{ word, category string }{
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

// interviewSpecs is the spec read for every product of search_<category>.json.
// Together they pass every compatibility check: AM5, DDR5, ATX, and 650 W for
// an estimated 283 W.
var interviewSpecs = map[string]string{
	"case":        `{"matchesCategory": true, "formFactors": ["ATX", "MATX", "ITX"]}`,
	"motherboard": `{"matchesCategory": true, "socket": "AM5", "memory": "DDR5", "formFactor": "ATX"}`,
	"cpu":         `{"matchesCategory": true, "socket": "AM5", "powerWatts": 88}`,
	"cooler":      `{"matchesCategory": true, "sockets": ["AM5", "AM4", "LGA1700"]}`,
	"memory":      `{"matchesCategory": true, "memory": "DDR5"}`,
	"storage":     `{"matchesCategory": true}`,
	"graphics":    `{"matchesCategory": true, "powerWatts": 115}`,
	"power":       `{"matchesCategory": true, "wattage": 650}`,
}

// The graphics card the fake verifier confirms, and the page it reads.
const (
	verifiedTitle = "RTX 4060 OC"
	verifiedPage  = "http://fake-digikala:8081/pages/rtx4060.html"
)

type fixtures struct {
	search      []byte
	searches    map[string][]byte // category → search_<category>.json
	products    map[int64][]byte
	interview   map[string]string // English product title → category
	pages       string
	wikiArticle string
}

func main() {
	addr := flag.String("addr", ":8081", "listen address")
	data := flag.String("data", "internal/digikala/testdata", "fixture directory")
	pages := flag.String("pages", "cmd/fake-digikala/pages", "fake manufacturer and Wikipedia pages")
	llmKey := flag.String("llm-key", "test-only-key", "bearer token the fake LLM accepts")
	flag.Parse()

	f, err := load(*data)
	if err != nil {
		log.Fatal(err)
	}
	f.pages = *pages

	mux := http.NewServeMux()
	mux.HandleFunc("GET /discovery/api/v2/search", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, f.searchFor(r.URL.Query().Get("q")))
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
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})

	log.Printf("fake-digikala listening on %s with %d products", *addr, len(f.products))
	server := &http.Server{Addr: *addr, Handler: logRequests(mux), ReadHeaderTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

// load reads search.json, every search_<category>.json and every
// product*.json fixture. Products of the category searches are served as
// products too, with their spec tables.
func load(dir string) (*fixtures, error) {
	f := &fixtures{searches: map[string][]byte{}, products: map[int64][]byte{}, interview: map[string]string{}}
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
				ID      int64  `json:"id"`
				TitleEn string `json:"title_en"`
			}
			if err := json.Unmarshal(raw, &p); err != nil || p.ID <= 0 || p.TitleEn == "" {
				return nil, fmt.Errorf("%s: a product needs an id and an English title", file)
			}
			f.products[p.ID], _ = json.Marshal(map[string]any{"status": 200, "data": map[string]any{"product": raw}})
			f.interview[p.TitleEn] = category
		}
	}
	return f, nil
}

func (f *fixtures) searchFor(query string) []byte {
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

// lastUser is the last user message.
func (req chatRequest) lastUser() string {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		if req.Messages[i].Role == "user" {
			return req.Messages[i].Content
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
	case "Step: chat":
		return assistant(chatReply(req.lastUser(), strings.Contains(system, "Do not ask"))), true
	case "Step: match":
		return assistant(matchReply(req.firstUser())), true
	case "Step: pick":
		return assistant(pickReply(req.firstUser())), true
	case "Step: verify":
		return verifyReply(req), true
	}
	category := ""
	if match := categoryLine.FindStringSubmatch(system); match != nil {
		category = match[1]
	}
	if content, ok := f.interviewRead(category, req.firstUser()); ok {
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
	if fixture != category {
		return `{"matchesCategory": false}`, true
	}
	return interviewSpecs[category], true
}

// chatReply asks which games when the visitor gave no number (or, when it
// may not ask, returns a list without a budget), and otherwise returns a
// gaming shopping list with the budget: the first number, in millions of
// tomans.
func chatReply(visitor string, final bool) string {
	run := digitRun.FindString(visitor)
	switch {
	case run == "" && final:
		return `{"needs": {"budgetTomans": 0, "needsGraphics": true, "parts": {}}}`
	case run == "":
		return `{"ask": "برای چه بازی‌هایی و با چه بودجه‌ای؟", "options": ["۸۰ میلیون تومان", "۱۵۰ میلیون تومان"]}`
	}
	millions, _ := strconv.Atoi(strings.Map(func(r rune) rune {
		if r >= '۰' && r <= '۹' {
			return '0' + r - '۰'
		}
		return r
	}, run))
	needs := map[string]any{"needs": map[string]any{
		"budgetTomans":  millions * 1_000_000,
		"summary":       "بازی در 1080p",
		"needsGraphics": true,
		"tier":          "premium",
		"cpuBrand":      "amd",
		"gpuBrand":      "nvidia",
		"priorities":    []string{"power_cuts"},
		"parts": map[string]any{
			"graphics": map[string]any{"want": "RTX 4060-class card for 1080p high settings", "query": "کارت گرافیک RTX 4060", "share": 0.3},
		},
	}}
	body, _ := json.Marshal(needs)
	return string(body)
}

// matchReply says no catalog part has a Digikala match.
func matchReply(user string) string {
	var entries []struct {
		PartID string `json:"partId"`
	}
	_ = json.Unmarshal([]byte(user), &entries)
	matches := map[string]any{}
	for _, e := range entries {
		matches[e.PartID] = nil
	}
	body, _ := json.Marshal(map[string]any{"matches": matches})
	return string(body)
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
