// Package interview turns a short chat into a validated shopping list.
package interview

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"shop-assist/internal/llm"
	"shop-assist/internal/specread"
)

// Turn is one message of the transcript the browser resends each time.
type Turn struct {
	Role string `json:"role"` // "visitor" | "assistant"
	Text string `json:"text"`
}

// ChatReply is either a follow-up question or the finished shopping list.
type ChatReply struct {
	Ask     string   `json:"ask,omitempty"`
	Options []string `json:"options,omitempty"` // tappable answers to Ask
	Needs   *Needs   `json:"needs,omitempty"`
}

var ErrInvalidTranscript = errors.New("invalid transcript")

const (
	maxTurns         = 9
	maxVisitorTurns  = 5
	maxVisitorRunes  = 600
	maxAssistantRune = 300
	maxQuestions     = 4
	maxOptions       = 4
	maxOptionRunes   = 40
)

// ValidateTranscript checks a transcript that may have been forged.
func ValidateTranscript(turns []Turn) error {
	if len(turns) < 1 || len(turns) > maxTurns {
		return fmt.Errorf("%w: need 1-%d turns", ErrInvalidTranscript, maxTurns)
	}
	visitors := 0
	for i, t := range turns {
		want, limit := "visitor", maxVisitorRunes
		if i%2 == 1 {
			want, limit = "assistant", maxAssistantRune
		}
		if t.Role != want {
			return fmt.Errorf("%w: turn %d must be from the %s", ErrInvalidTranscript, i+1, want)
		}
		if n := utf8.RuneCountInString(strings.TrimSpace(t.Text)); n < 1 || n > limit {
			return fmt.Errorf("%w: turn %d must be 1-%d characters", ErrInvalidTranscript, i+1, limit)
		}
		if want == "visitor" {
			visitors++
		}
	}
	if turns[len(turns)-1].Role != "visitor" {
		return fmt.Errorf("%w: must end with a visitor turn", ErrInvalidTranscript)
	}
	if visitors > maxVisitorTurns {
		return fmt.Errorf("%w: too many visitor turns", ErrInvalidTranscript)
	}
	return nil
}

// Final reports whether the AI must now return the shopping list.
func Final(turns []Turn, suggestNow bool) bool {
	if suggestNow {
		return true
	}
	asked := 0
	for _, t := range turns {
		if t.Role == "assistant" {
			asked++
		}
	}
	return asked >= maxQuestions
}

const chatPrompt = `Step: chat
You help a visitor in Iran choose parts for a desktop PC. Be brief and friendly. Never name prices.
Ask one short question per turn, and give 2-4 short answers the visitor can tap (each under 40 characters). Skip anything the visitor already told you. Ask, in order of need:
1. What the PC is for (games and resolution, or work apps such as editing, rendering or AI), if missing.
2. The budget in tomans, if missing.
3. The tier: economy (best value), balanced, or premium (trusted brands, quality power supply and motherboard).
4. Only for gaming or work builds: a CPU brand (Intel or AMD) and graphics brand (Nvidia, AMD or Intel); always offer "no preference". Nvidia suits CUDA work such as rendering and AI.
5. Priorities: quiet, upgrade later, power cuts or unstable voltage, small case, RGB, Wi-Fi.
To ask, reply with JSON only: {"ask": "your question", "options": ["answer", "answer"]}
When you know enough, reply with JSON only, in this shape:
{"ready": true, "needs": {"budgetTomans": 60000000, "summary": "one line about the use", "needsGraphics": true, "tier": "balanced", "cpuBrand": "", "gpuBrand": "nvidia", "priorities": ["power_cuts"], "parts": {"<category>": {"want": "short description, e.g. RTX 4060-class card for 1080p high settings", "query": "Digikala search text in Persian", "share": 0.2}}}}
Category ids: case, motherboard, cpu, cooler, memory, storage, graphics, power. Shares are fractions of the budget. budgetTomans is a plain number in tomans.
tier is economy, balanced or premium. cpuBrand is intel, amd or "" (no preference). gpuBrand is nvidia, amd, intel or "". priorities uses only: quiet, upgrade, power_cuts, small, rgb, wifi.
`

// ChatPrompt builds the messages for one chat turn; locale is "fa" or "en".
func ChatPrompt(turns []Turn, locale string, final bool) []llm.Message {
	system := chatPrompt
	if locale == "fa" {
		system += "Reply in Persian.\n"
	} else {
		system += "Reply in English.\n"
	}
	if final {
		system += "Do not ask; return needs now.\n"
	}
	msgs := []llm.Message{{Role: "system", Content: system}}
	for _, t := range turns {
		role := "user"
		if t.Role == "assistant" {
			role = "assistant"
		}
		msgs = append(msgs, llm.Message{Role: role, Content: strings.TrimSpace(t.Text)})
	}
	return msgs
}

// ParseChat reads the AI's reply: a question, or (always, when final) a
// normalized shopping list.
func ParseChat(reply string, final bool) (ChatReply, error) {
	obj, ok := specread.FirstObject(reply)
	if !ok {
		// The model sometimes asks its question as bare text instead of
		// {"ask": ...}. Take it as the question, unless the list is due or
		// the text looks like broken JSON.
		if !final && !strings.ContainsAny(reply, "{}") {
			return askReply(reply)
		}
		return ChatReply{}, errors.New("no JSON object in reply")
	}
	if raw, has := obj["needs"]; has && string(raw) != "null" {
		var n Needs
		if err := json.Unmarshal(raw, &n); err != nil {
			return ChatReply{}, fmt.Errorf("bad needs: %w", err)
		}
		n, err := n.Normalize()
		if err != nil {
			return ChatReply{}, err
		}
		return ChatReply{Needs: &n}, nil
	}
	if final {
		return ChatReply{}, errors.New("reply has no needs")
	}
	var ask string
	if err := json.Unmarshal(obj["ask"], &ask); err != nil {
		return ChatReply{}, errors.New("reply has neither ask nor needs")
	}
	out, err := askReply(ask)
	if err != nil {
		return ChatReply{}, err
	}
	out.Options = parseOptions(obj["options"])
	return out, nil
}

func askReply(ask string) (ChatReply, error) {
	ask = strings.TrimSpace(ask)
	if n := utf8.RuneCountInString(ask); n < 1 || n > maxAssistantRune {
		return ChatReply{}, errors.New("ask must be 1-300 characters")
	}
	return ChatReply{Ask: ask}, nil
}

// parseOptions keeps up to maxOptions distinct, trimmed answers of
// 1-maxOptionRunes runes. Anything unusable is dropped, never an error.
func parseOptions(raw json.RawMessage) []string {
	var list []string
	if len(raw) == 0 || json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []string
	for _, o := range list {
		o = strings.Join(strings.Fields(o), " ")
		if n := utf8.RuneCountInString(o); n < 1 || n > maxOptionRunes || slices.Contains(out, o) {
			continue
		}
		if out = append(out, o); len(out) == maxOptions {
			break
		}
	}
	return out
}
