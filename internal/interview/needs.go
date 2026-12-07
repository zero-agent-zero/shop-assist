package interview

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"shop-assist/internal/builder"
)

// PartNeed describes one wanted part.
type PartNeed struct {
	Want  string  `json:"want"`  // at most 160 runes
	Query string  `json:"query"` // Digikala search text, 1-80 runes
	Share float64 `json:"share"` // of the budget; normalized so all shares sum to 1
}

// Needs is the shopping list the chat produces.
type Needs struct {
	BudgetTomans  int64                         `json:"budgetTomans"`
	Summary       string                        `json:"summary"` // at most 200 runes
	NeedsGraphics bool                          `json:"needsGraphics"`
	Parts         map[builder.Category]PartNeed `json:"parts"`
}

// ErrBudgetNeeded means the shopping list has no budget yet.
var ErrBudgetNeeded = errors.New("budget needed")

const minBudgetTomans = 1_000_000

var defaultShares = map[builder.Category]float64{
	builder.CPU:         0.20,
	builder.Graphics:    0.30,
	builder.Motherboard: 0.12,
	builder.Memory:      0.07,
	builder.Storage:     0.07,
	builder.Power:       0.08,
	builder.Case:        0.06,
	builder.Cooler:      0.04,
}

var defaultQueries = map[builder.Category]string{
	builder.CPU:         "پردازنده",
	builder.Graphics:    "کارت گرافیک",
	builder.Motherboard: "مادربرد",
	builder.Memory:      "رم کامپیوتر",
	builder.Storage:     "اس اس دی",
	builder.Power:       "پاور کامپیوتر",
	builder.Case:        "کیس کامپیوتر",
	builder.Cooler:      "خنک کننده پردازنده",
}

func truncateRunes(s string, limit int) string {
	if utf8.RuneCountInString(s) <= limit {
		return s
	}
	return string([]rune(s)[:limit])
}

// Normalize validates the budget and fills in and cleans the parts.
func (n Needs) Normalize() (Needs, error) {
	switch {
	case n.BudgetTomans == 0:
		return Needs{}, ErrBudgetNeeded
	case n.BudgetTomans < minBudgetTomans || n.BudgetTomans > builder.MaxPriceTomans:
		return Needs{}, fmt.Errorf("budget must be between %d and %d tomans", minBudgetTomans, int64(builder.MaxPriceTomans))
	}
	out := Needs{
		BudgetTomans:  n.BudgetTomans,
		Summary:       truncateRunes(strings.TrimSpace(n.Summary), 200),
		NeedsGraphics: n.NeedsGraphics,
		Parts:         map[builder.Category]PartNeed{},
	}
	var total float64
	for _, c := range builder.Categories {
		if c == builder.Graphics && !n.NeedsGraphics {
			continue
		}
		part := n.Parts[c]
		part.Want = truncateRunes(strings.TrimSpace(part.Want), 160)
		part.Query = strings.Join(strings.FieldsFunc(part.Query, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
		if r := utf8.RuneCountInString(part.Query); r < 1 || r > 80 {
			part.Query = defaultQueries[c]
		}
		if math.IsNaN(part.Share) || part.Share < 1e-6 || part.Share > 1 {
			part.Share = defaultShares[c]
		}
		total += part.Share
		out.Parts[c] = part
	}
	for c, part := range out.Parts {
		part.Share /= total
		out.Parts[c] = part
	}
	return out, nil
}
