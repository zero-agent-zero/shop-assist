package partfill

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
)

// Conversant is a chat model that can call tools (llm.Client).
type Conversant interface {
	Converse(ctx context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error)
}

const (
	huntSearches = 3  // searches the model may run for one product
	huntTurns    = 5  // model calls for one product
	huntResults  = 12 // results shown to the model per search
)

var searchTool = llm.Tool{
	Name:        "search_shop",
	Description: "Search the shop's catalog. Returns up to 12 listings as: id | title | price in tomans.",
	Parameters: json.RawMessage(`{"type":"object","properties":{"query":{"type":"string",` +
		`"description":"Short query: the maker and model in Latin letters, or the words the shop would use."}},` +
		`"required":["query"],"additionalProperties":false}`),
}

// huntPrompt asks the model to find the product in one shop.
func huntPrompt(category builder.Category, from shop.Listing, code string) []llm.Message {
	system := `Step: hunt
You find one computer part in an online shop. The shop's search is weak: the
part's full title found nothing, so try shorter queries with search_shop, such
as the maker and model in Latin letters ("Green AVA"), the model alone, or the
Persian words the shop may use. You may search at most 3 times.

Then answer with JSON only: {"same":["<id>", ...]}, the ids of listings that
are this exact product: the same maker, model, revision, size and capacity.
A colour may differ. When none is, or you are unsure, answer {"same":[]}.
Never list an id that no search returned.`
	user := fmt.Sprintf("Category: %s\nShop: %s\nProduct: %s", category, code, from.Title)
	if from.TitleEn != "" {
		user += "\nEnglish title: " + from.TitleEn
	}
	return []llm.Message{{Role: "system", Content: system}, {Role: "user", Content: user}}
}

// hunt lets the model search one shop for the product with its own queries
// and returns the listings it says are the same product. The matcher still
// compares them before any part is joined.
func (f *Filler) hunt(ctx context.Context, category builder.Category, from shop.Listing, code string) []shop.Listing {
	if f.o.Chat == nil || !f.o.Allow() || f.backedOff() {
		return nil
	}
	messages := huntPrompt(category, from, code)
	results := map[string]shop.Listing{}
	searches := 0
	for turn := 0; turn < huntTurns; turn++ {
		tools := []llm.Tool{searchTool}
		if searches >= huntSearches {
			tools = nil
		}
		call, cancel := context.WithTimeout(llm.WithReasoningEffort(ctx, "low"), f.o.HuntTimeout)
		reply, err := f.o.Chat.Converse(call, messages, tools)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("partfill: hunt for a %s in %s failed: %v", category, code, err)
				f.fail()
			}
			return nil
		}
		if len(reply.ToolCalls) == 0 {
			if f.o.Trace != nil {
				f.o.Trace("answer: %s", reply.Content)
			}
			return pickSame(reply.Content, results)
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: reply.Content, ToolCalls: reply.ToolCalls})
		for _, tc := range reply.ToolCalls {
			messages = append(messages, llm.Message{Role: "tool", ToolCallID: tc.ID,
				Content: f.runSearch(ctx, tc, code, &searches, results)})
		}
	}
	return nil
}

// runSearch runs one search_shop call and writes its results for the model.
func (f *Filler) runSearch(ctx context.Context, tc llm.ToolCall, code string, searches *int, results map[string]shop.Listing) string {
	var args struct {
		Query string `json:"query"`
	}
	if tc.Name != searchTool.Name || json.Unmarshal([]byte(tc.Arguments), &args) != nil || strings.TrimSpace(args.Query) == "" {
		return "error: call search_shop with a query"
	}
	if *searches >= huntSearches {
		return "error: no searches left; answer now"
	}
	*searches++
	query := strings.TrimSpace(args.Query)
	if f.o.Trace != nil {
		f.o.Trace("search %s: %q", code, query)
	}
	if len([]rune(query)) > maxQueryRunes {
		query = string([]rune(query)[:maxQueryRunes])
	}
	found, err := f.o.Shops.SearchShop(ctx, code, query)
	if err != nil {
		if f.o.Trace != nil {
			f.o.Trace("search failed: %v", err)
		}
		return "error: the shop did not answer"
	}
	var b strings.Builder
	n := 0
	for _, l := range found {
		if l.Ref.Shop != code || n >= huntResults {
			continue
		}
		n++
		results[l.Ref.ID] = l
		price := "not for sale"
		if l.PriceTomans != nil {
			price = fmt.Sprint(*l.PriceTomans)
		}
		fmt.Fprintf(&b, "%s | %s | %s\n", l.Ref.ID, l.Title, price)
	}
	if n == 0 {
		return "no results"
	}
	return b.String()
}

// pickSame reads the model's answer: only ids a search returned count.
func pickSame(content string, results map[string]shop.Listing) []shop.Listing {
	content = strings.TrimSpace(content)
	if i, j := strings.Index(content, "{"), strings.LastIndex(content, "}"); i >= 0 && j > i {
		content = content[i : j+1]
	}
	var answer struct {
		Same []json.RawMessage `json:"same"`
	}
	if json.Unmarshal([]byte(content), &answer) != nil {
		return nil
	}
	var out []shop.Listing
	seen := map[string]bool{}
	for _, raw := range answer.Same {
		var id string
		if json.Unmarshal(raw, &id) != nil {
			id = strings.TrimSpace(string(raw)) // a number id
		}
		if l, ok := results[id]; ok && !seen[id] {
			seen[id] = true
			out = append(out, l)
		}
	}
	return out
}

func (f *Filler) backedOff() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return !f.failed.IsZero() && f.o.Now().Sub(f.failed) < time.Minute
}

func (f *Filler) fail() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failed = f.o.Now()
}
