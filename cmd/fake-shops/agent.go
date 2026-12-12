package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const (
	agentRepairNote   = "agent-repair-fixture"
	agentSearchQuery  = "agent-compatible-board"
	checkSocketToolID = "call_check_socket"
	searchBoardToolID = "call_search_board"

	agentIntelCPU   = 40000931
	agentIntelBoard = 40000921
	agentAM5Board   = 40000922
)

func (f *fixtures) installAgentSearches() error {
	// Custom fixture directories can still serve the regular interview.
	if f.products[agentIntelCPU] == nil || f.products[agentIntelBoard] == nil || f.products[agentAM5Board] == nil {
		return nil
	}
	for _, spec := range []struct {
		name, base string
		productID  int64
	}{
		{name: "agent_cpu", base: "cpu", productID: agentIntelCPU},
		{name: "agent_motherboard", base: "motherboard", productID: agentIntelBoard},
		{name: "agent_replacement", productID: agentAM5Board},
	} {
		var payload struct {
			Data struct {
				Product json.RawMessage `json:"product"`
			} `json:"data"`
		}
		body := f.products[spec.productID]
		if err := json.Unmarshal(body, &payload); err != nil {
			return err
		}
		var product struct {
			TitleEn string `json:"title_en"`
		}
		if err := json.Unmarshal(payload.Data.Product, &product); err != nil {
			return err
		}

		category := spec.base
		if category == "" {
			category = "motherboard"
		}
		f.interview[product.TitleEn] = category
		var widgets []json.RawMessage
		if spec.base != "" {
			var base struct {
				Data struct {
					Widgets []struct {
						Data struct {
							Widgets []json.RawMessage `json:"widgets"`
						} `json:"data"`
					} `json:"widgets"`
				} `json:"data"`
			}
			if err := json.Unmarshal(f.searches[spec.base], &base); err != nil {
				return err
			}
			for _, group := range base.Data.Widgets {
				widgets = append(widgets, group.Data.Widgets...)
			}
		}

		widget, _ := json.Marshal(map[string]any{"type": "product", "data": payload.Data.Product})
		widgets = append(widgets, widget)
		group := map[string]any{"type": "vertical_product_listing", "data": map[string]any{
			"total_hits": len(widgets), "widgets": widgets,
		}}
		response, err := json.Marshal(map[string]any{"status": 200, "data": map[string]any{"widgets": []any{group}}})
		if err != nil {
			return err
		}
		f.searches[spec.name] = response
	}
	return nil
}

func (req chatRequest) toolResult(id string) string {
	for _, message := range req.Messages {
		if message.Role == "tool" && message.ToolCallID == id {
			return message.Content
		}
	}
	return ""
}

func agentTool(id, name string, args any) map[string]any {
	body, _ := json.Marshal(args)
	return map[string]any{"role": "assistant", "content": nil, "tool_calls": []any{map[string]any{
		"id": id, "type": "function",
		"function": map[string]string{"name": name, "arguments": string(body)},
	}}}
}

func (f *fixtures) agentReply(req chatRequest) (map[string]any, bool) {
	var input struct {
		VisitorNote string `json:"visitorNote"`
	}
	if json.Unmarshal([]byte(req.firstUser()), &input) != nil {
		return nil, false
	}
	final := pickReply(req.firstUser())
	if input.VisitorNote != agentRepairNote {
		return assistant(final), true
	}
	var pick struct {
		Picks        map[string]string   `json:"picks"`
		Why          map[string]string   `json:"why"`
		Alternatives map[string][]string `json:"alternatives"`
	}
	if json.Unmarshal([]byte(final), &pick) != nil {
		return nil, false
	}

	checked := req.toolResult(checkSocketToolID)
	if checked == "" {
		id, ok := f.candidateID(req.firstUser(), agentIntelBoard)
		if !ok {
			return nil, false
		}
		pick.Picks["motherboard"] = id
		return agentTool(checkSocketToolID, "check_build", map[string]any{"picks": pick.Picks}), true
	}
	type checkFailure struct {
		Rule string `json:"rule"`
	}
	var check struct {
		Failures []checkFailure `json:"failures"`
	}
	if json.Unmarshal([]byte(checked), &check) != nil || !slices.ContainsFunc(check.Failures, func(failure checkFailure) bool {
		return failure.Rule == "cpu_socket"
	}) {
		return nil, false
	}
	searched := req.toolResult(searchBoardToolID)
	if searched == "" {
		f.statsMu.Lock()
		f.mismatchChecks++
		f.statsMu.Unlock()
		return agentTool(searchBoardToolID, "search_parts", map[string]string{"slot": "motherboard", "query": agentSearchQuery}), true
	}
	type candidate struct {
		ID    string `json:"id"`
		Title string `json:"title"`
		Specs struct {
			Socket string `json:"socket"`
		} `json:"specs"`
	}
	var found []candidate
	if json.Unmarshal([]byte(searched), &found) != nil {
		var wrapped struct {
			Candidates []candidate `json:"candidates"`
		}
		if json.Unmarshal([]byte(searched), &wrapped) == nil {
			found = wrapped.Candidates
		}
	}
	replacement := ""
	{
		full := f.titleFa(agentAM5Board)
		for _, c := range found {
			if c.Specs.Socket == "AM5" && titleMatches(c.Title, full) {
				replacement = c.ID
			}
		}
	}
	if replacement == "" {
		return nil, false
	}
	f.statsMu.Lock()
	f.completedSearches++
	f.statsMu.Unlock()
	pick.Picks["motherboard"] = replacement
	pick.Why["motherboard"] = "سوکت این مادربرد با پردازنده سازگار است"
	body, _ := json.Marshal(pick)
	return assistant(string(body)), true
}

// titleFa is the Persian title of a fixture product.
func (f *fixtures) titleFa(productID int64) string {
	var payload struct {
		Data struct {
			Product struct {
				Title string `json:"title_fa"`
			} `json:"product"`
		} `json:"data"`
	}
	_ = json.Unmarshal(f.products[productID], &payload)
	return payload.Data.Product.Title
}

// titleMatches reports whether a candidate's (possibly shortened) title is the full title.
func titleMatches(candidate, full string) bool {
	return full != "" && candidate != "" && strings.HasPrefix(full, strings.TrimSuffix(candidate, "…"))
}

// candidateID finds the build's candidate for a fixture product in the first
// user message: candidate IDs are part IDs only the app knows.
func (f *fixtures) candidateID(user string, productID int64) (string, bool) {
	var payload struct {
		Categories map[string]struct {
			Candidates []struct {
				ID    string `json:"id"`
				Title string `json:"title"`
			} `json:"candidates"`
		} `json:"categories"`
	}
	_ = json.Unmarshal([]byte(user), &payload)
	full := f.titleFa(productID)
	for _, list := range payload.Categories {
		for _, c := range list.Candidates {
			if titleMatches(c.Title, full) {
				return c.ID, true
			}
		}
	}
	return "", false
}

func (f *fixtures) respond(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Input string `json:"input"`
		Tools []struct {
			Type       string `json:"type"`
			Name       string `json:"name"`
			Parameters struct {
				Properties map[string]json.RawMessage `json:"properties"`
			} `json:"parameters"`
			Filters struct {
				Domains []string `json:"allowed_domains"`
			} `json:"filters"`
		} `json:"tools"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	output := []any{map[string]any{"type": "message", "content": []any{map[string]string{
		"type": "output_text", "text": "No verified specification was available for that product.",
	}}}}
	if strings.Contains(req.Input, verifiedTitle) {
		var allowedHost, asksPower bool
		for _, tool := range req.Tools {
			allowedHost = allowedHost || (tool.Type == "web_search" && slices.Contains(tool.Filters.Domains, "fake-shops"))
			asksPower = asksPower || (tool.Type == "function" && tool.Name == "save_specs" &&
				tool.Parameters.Properties["powerWatts"] != nil && tool.Parameters.Properties["sourceUrl"] != nil)
		}
		if !allowedHost || !asksPower {
			http.Error(w, "expected filtered graphics power lookup", http.StatusBadRequest)
			return
		}
		f.statsMu.Lock()
		f.webReads++
		f.statsMu.Unlock()
		args, _ := json.Marshal(map[string]any{"powerWatts": 115, "sourceUrl": webSourcePage})
		output = []any{
			map[string]string{"type": "web_search_call", "status": "completed"},
			map[string]string{"type": "function_call", "call_id": "call_save_specs", "name": "save_specs", "arguments": string(args)},
		}
	}
	body, err := json.Marshal(map[string]any{"status": "completed", "output": output})
	if err != nil {
		http.Error(w, fmt.Sprint(err), http.StatusInternalServerError)
		return
	}
	writeJSON(w, body)
}
