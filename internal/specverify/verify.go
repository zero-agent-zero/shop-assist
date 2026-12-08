package specverify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
	"shop-assist/internal/llm"
	"shop-assist/internal/specread"
	"shop-assist/internal/specsource"
)

const (
	maxToolCalls = 4
	maxTurns     = 5
	overallLimit = 60 * time.Second
)

// Conversant talks to a language model that may call tools.
type Conversant interface {
	Converse(ctx context.Context, messages []llm.Message, tools []llm.Tool) (llm.Reply, error)
}

// PageSource fetches the outside pages the model may read.
type PageSource interface {
	FetchPage(ctx context.Context, url string) (specsource.Page, error)
	SearchWikipedia(ctx context.Context, query string) ([]string, error)
	ReadWikipedia(ctx context.Context, title string) (specsource.Page, error)
}

// Verifier has the model check a candidate against outside pages.
type Verifier struct {
	chat  Conversant
	pages PageSource
}

// NewVerifier builds a Verifier.
func NewVerifier(chat Conversant, pages PageSource) *Verifier {
	return &Verifier{chat: chat, pages: pages}
}

func schema(prop, desc string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"type":"object","properties":{%q:{"type":"string","description":%q}},"required":[%q],"additionalProperties":false}`, prop, desc, prop))
}

func toolsFor(category builder.Category) []llm.Tool {
	tools := []llm.Tool{{
		Name:        "fetch_spec_page",
		Description: "Fetch a manufacturer product or specification page and return its text.",
		Parameters:  schema("url", "Full https URL of the manufacturer page"),
	}}
	if category == builder.CPU || category == builder.Graphics {
		tools = append(tools,
			llm.Tool{Name: "search_wikipedia", Description: "Search Wikipedia and return matching article titles.",
				Parameters: schema("query", "Search words, e.g. the product name")},
			llm.Tool{Name: "read_wikipedia", Description: "Read a Wikipedia article by title and return its text.",
				Parameters: schema("title", "Exact article title from a search result")},
		)
	}
	return tools
}

var integratedGraphicsGuide = `"integratedGraphics": true or false, whether the CPU has built-in graphics (an iGPU)`

func systemPrompt(c Candidate) string {
	var b strings.Builder
	b.WriteString("Step: verify\n")
	b.WriteString("You check a PC part found on Digikala against the manufacturer's own page")
	if c.Category == builder.CPU || c.Category == builder.Graphics {
		b.WriteString(" or Wikipedia")
	}
	b.WriteString(".\n")
	fmt.Fprintf(&b, "Category: %s\n", c.Category)
	b.WriteString("Use the tools to read a page for this exact product, then reply with one JSON object only, no prose:\n")
	b.WriteString(`{"identity": "confirmed"|"different"|"not_found", "manufacturer": "...", "model": "...", "sourceUrl": "...", "fields": {"<field>": {"status": "confirmed"|"different"|"not_found", "value": ...}}}` + "\n")
	b.WriteString("- identity: confirmed only when the page you read is for the very same product (same model and variant) as the Digikala listing; different when it is another product; not_found when you found no page.\n")
	b.WriteString("- manufacturer and model: the maker and model name as the page states them.\n")
	b.WriteString("- sourceUrl: the URL of a page you actually fetched with a tool.\n")
	fields := RequiredFields(c.Category)
	if len(fields) == 0 {
		b.WriteString("- fields: leave it empty for this category.\n")
	} else {
		b.WriteString("- fields: one entry for each of these fields. status confirmed only when the page states the same value as the Digikala reading; different when the page states another value, and also when the Digikala reading lacks the field (or shows it empty) and the page states it (put the page's value in value, shaped like the field); not_found when the page does not say. Fields:\n")
		for _, f := range fields {
			guide := specread.FieldGuide(c.Category, f)
			if f == fieldIntegratedGraphics {
				guide = integratedGraphicsGuide
			}
			fmt.Fprintf(&b, "  - %s\n", guide)
		}
	}
	b.WriteString("Only use what the pages say. Never guess; when unsure answer not_found.")
	return b.String()
}

func userPrompt(c Candidate) string {
	specs, _ := json.Marshal(builder.KnownSpecs(c.Category, c.Specs))
	prompt := fmt.Sprintf("Digikala title: %s\nDigikala reading of the specs: %s", c.Title, specs)
	var have map[string]json.RawMessage
	_ = json.Unmarshal(specs, &have)
	for _, f := range RequiredFields(c.Category) {
		if v, ok := have[f]; !ok || string(v) == "null" || string(v) == `""` || string(v) == "[]" {
			prompt += fmt.Sprintf("\n%s: (not in the Digikala reading)", f)
		}
	}
	return prompt
}

// Verify runs the verification conversation. It returns a part only when
// Decide accepts the model's report; any failure to learn is (_, false, nil),
// and an error means the model could not be reached. allow is asked before
// every model turn.
func (v *Verifier) Verify(ctx context.Context, c Candidate, allow func() bool) (catalog.Part, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, overallLimit)
	defer cancel()
	messages := []llm.Message{
		{Role: "system", Content: systemPrompt(c)},
		{Role: "user", Content: userPrompt(c)},
	}
	tools := toolsFor(c.Category)
	fetched := map[string]bool{}
	used := 0
	for turn := 0; turn < maxTurns; turn++ {
		if allow == nil || !allow() {
			return catalog.Part{}, false, nil
		}
		offered := tools
		if used >= maxToolCalls {
			offered = nil
		}
		reply, err := v.chat.Converse(ctx, messages, offered)
		if err != nil {
			return catalog.Part{}, false, err
		}
		if len(reply.ToolCalls) == 0 {
			return decideReply(c, reply.Content, fetched)
		}
		messages = append(messages, llm.Message{Role: "assistant", Content: reply.Content, ToolCalls: reply.ToolCalls})
		for _, call := range reply.ToolCalls {
			result := "tool limit reached"
			if used < maxToolCalls {
				used++
				result = v.runTool(ctx, call, c.Category, fetched)
			}
			messages = append(messages, llm.Message{Role: "tool", Content: result, ToolCallID: call.ID})
		}
	}
	return catalog.Part{}, false, nil
}

func decideReply(c Candidate, content string, fetched map[string]bool) (catalog.Part, bool, error) {
	obj, ok := specread.FirstObject(content)
	if !ok {
		return catalog.Part{}, false, nil
	}
	raw, err := json.Marshal(obj)
	if err != nil {
		return catalog.Part{}, false, nil
	}
	var r Report
	if json.Unmarshal(raw, &r) != nil {
		return catalog.Part{}, false, nil
	}
	part, ok := Decide(c, r, fetched)
	return part, ok, nil
}

func (v *Verifier) runTool(ctx context.Context, call llm.ToolCall, category builder.Category, fetched map[string]bool) string {
	var args struct {
		URL   string `json:"url"`
		Query string `json:"query"`
		Title string `json:"title"`
	}
	if err := json.Unmarshal([]byte(call.Arguments), &args); err != nil {
		return "invalid arguments"
	}
	wiki := category == builder.CPU || category == builder.Graphics
	switch {
	case call.Name == "fetch_spec_page":
		page, err := v.pages.FetchPage(ctx, args.URL)
		return pageResult(page, err, args.URL, fetched)
	case call.Name == "search_wikipedia" && wiki:
		titles, err := v.pages.SearchWikipedia(ctx, args.Query)
		if err != nil {
			return toolError(err)
		}
		if len(titles) == 0 {
			return "no results"
		}
		return strings.Join(titles, "\n")
	case call.Name == "read_wikipedia" && wiki:
		page, err := v.pages.ReadWikipedia(ctx, args.Title)
		return pageResult(page, err, "", fetched)
	}
	return "unknown tool"
}

func pageResult(page specsource.Page, err error, requested string, fetched map[string]bool) string {
	if err != nil {
		return toolError(err)
	}
	if page.URL == "" {
		return "unavailable"
	}
	fetched[page.URL] = true
	if requested != "" {
		fetched[requested] = true
	}
	return "URL: " + page.URL + "\nTitle: " + page.Title + "\n\n" + page.Text
}

func toolError(err error) string {
	if errors.Is(err, specsource.ErrNotAllowed) {
		return "not allowed"
	}
	return "unavailable"
}
