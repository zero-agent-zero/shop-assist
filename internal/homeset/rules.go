// Package homeset plans a household's set of appliances (jahizieh): it turns
// answers about a home into appliance sizes, finds what the shops sell of them
// and picks one of each within one budget. Sizes, candidates and the budget
// are decided here; a language model only chooses among the candidates.
package homeset

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"shop-assist/internal/appliance"
)

// Answers to the interview. An empty string leaves a question open.
type Answers struct {
	People string            `json:"people"` // couple | family | large
	Area   string            `json:"area"`   // small | medium | large
	Guests bool              `json:"guests"`
	Wants  map[string]string `json:"wants"` // kind -> must | nice
	// Asked only when the appliance is wanted; they are choice codes of its kind.
	Cooling string `json:"cooling"`
	Screen  string `json:"screen"`
	Vacuum  string `json:"vacuum"`
	Stove   string `json:"stove"`

	BudgetTomans int64  `json:"budgetTomans"`
	Origin       string `json:"origin"` // iranian | foreign
	// Brands is the maker wanted for a kind, by its Latin name. It goes before Origin.
	Brands     map[string]string `json:"brands"`
	Priorities []string          `json:"priorities"`
	Note       string            `json:"note"`
}

const (
	must = "must"
	nice = "nice"

	MaxBudgetTomans = 1_000_000_000_000
	maxNoteRunes    = 300
)

var (
	ErrInvalidAnswers = errors.New("invalid answers")
	ErrBudgetNeeded   = errors.New("budget needed")
)

var priorities = map[string]string{
	"energy":  "low energy use",
	"quiet":   "quiet operation",
	"service": "after-sales service and spare parts in Iran",
	"simple":  "easy to use",
}

// Need is one appliance to find.
type Need struct {
	Kind   string `json:"kind"`
	Choice string `json:"choice,omitempty"` // "" is any
	Must   bool   `json:"must"`
}

// Guide is what sets of these appliances cost at three levels.
type Guide struct {
	Economy  int64 `json:"economy"`
	Balanced int64 `json:"balanced"`
	Premium  int64 `json:"premium"`
}

// Plan is what the answers lead to before any shop is asked.
type Plan struct {
	Needs []Need `json:"needs"`
	Guide Guide  `json:"guide"`
}

func oneOf(value string, allowed ...string) bool { return slices.Contains(allowed, value) }

// NewPlan checks the answers and sizes each wanted appliance. The budget may
// still be missing.
func NewPlan(a Answers) (Plan, error) {
	if !oneOf(a.People, "couple", "family", "large") || !oneOf(a.Area, "small", "medium", "large") ||
		!oneOf(a.Origin, "", "iranian", "foreign") || a.BudgetTomans < 0 || a.BudgetTomans > MaxBudgetTomans ||
		utf8.RuneCountInString(a.Note) > maxNoteRunes || len(a.Wants) == 0 || len(a.Priorities) > len(priorities) {
		return Plan{}, ErrInvalidAnswers
	}
	for _, p := range a.Priorities {
		if priorities[p] == "" {
			return Plan{}, ErrInvalidAnswers
		}
	}
	for code, want := range a.Wants {
		if _, ok := appliance.Find(code); !ok || !oneOf(want, must, nice) {
			return Plan{}, ErrInvalidAnswers
		}
	}
	for code, maker := range a.Brands {
		if a.Wants[code] == "" || appliance.MakerName(maker) == "" {
			return Plan{}, ErrInvalidAnswers
		}
	}
	var plan Plan
	for _, kind := range appliance.Kinds {
		want := a.Wants[kind.Code]
		if want == "" {
			continue
		}
		choice := a.choice(kind.Code)
		if _, ok := kind.Choice(choice); !ok && choice != "" {
			return Plan{}, ErrInvalidAnswers
		}
		plan.Needs = append(plan.Needs, Need{Kind: kind.Code, Choice: choice, Must: want == must})
		levels := going(kind.Code, choice)
		plan.Guide.Economy += levels[0] * million
		plan.Guide.Balanced += levels[1] * million
		plan.Guide.Premium += levels[2] * million
	}
	return plan, nil
}

// choice is the size (or sort) of an appliance that suits the home. A set is
// bought once for many years, so a couple is given room to grow unless the
// home is small.
func (a Answers) choice(kind string) string {
	couple, large := a.People == "couple", a.People == "large"
	tight := a.Area == "small"
	switch kind {
	case "refrigerator":
		switch {
		case couple && tight && !a.Guests:
			return "small"
		case !tight && (large || a.Guests && a.People == "family"):
			return "large"
		}
		return "medium"
	case "washer":
		switch {
		case couple && tight:
			return "small"
		case large:
			return "large"
		}
		return "medium"
	case "dishwasher":
		switch {
		case tight && couple:
			return "small"
		case large || a.Guests:
			return "large"
		}
		return "medium"
	case "microwave", "airfryer", "ricecooker":
		switch {
		case large:
			return "large"
		case couple && !a.Guests:
			return "small"
		}
		return "medium"
	case "tv":
		return or(a.Screen, a.Area)
	case "airconditioner":
		return or(a.Cooling, a.Area)
	case "vacuum":
		return or(a.Vacuum, "canister")
	case "stove":
		return or(a.Stove, "standing")
	case "iron":
		return "steam"
	}
	return ""
}

func or(value, fallback string) string {
	if value != "" {
		return value
	}
	return fallback
}

const million = 1_000_000

// prices are the going prices in million tomans: the first quartile, median
// and third quartile of what both shops sold on 2026-12-25. They set the
// budget step's levels, each appliance's share of the budget and which
// listings are too cheap to be the real thing. Update them when prices move.
var prices = map[string]map[string][3]int64{
	"refrigerator":   {"small": {41, 66, 83}, "medium": {118, 158, 190}, "large": {228, 319, 366}},
	"washer":         {"small": {81, 91, 97}, "medium": {115, 135, 174}, "large": {122, 184, 231}},
	"dishwasher":     {"small": {140, 228, 335}, "medium": {144, 200, 266}, "large": {138, 157, 200}},
	"tv":             {"small": {48, 61, 84}, "medium": {116, 128, 150}, "large": {195, 269, 345}},
	"airconditioner": {"small": {99, 118, 160}, "medium": {145, 157, 190}, "large": {173, 210, 282}},
	"vacuum":         {"canister": {21, 29, 43}, "stick": {9, 17, 30}, "robot": {78, 160, 202}},
	"microwave":      {"small": {28, 34, 39}, "medium": {39, 65, 77}, "large": {39, 49, 63}},
	"airfryer":       {"small": {22, 24, 35}, "medium": {26, 30, 37}, "large": {19, 30, 37}},
	"stove":          {"standing": {27, 50, 80}, "builtin": {20, 35, 39}},
	"ricecooker":     {"small": {9, 10, 13}, "medium": {12, 15, 28}, "large": {12, 14, 23}},
	"teamaker":       {"": {13, 16, 25}, "stacked": {13, 16, 25}, "beside": {11, 13, 22}},
	"iron":           {"steam": {5, 12, 20}, "steamer": {19, 28, 50}},
}

func going(kind, choice string) [3]int64 { return prices[kind][choice] }

// iranian are makers people in Iran call domestic; every other known maker
// counts as foreign.
var iranian = strings.Fields(`snowa pakshoma xvision gplus sam absal arj parskhazar emersun himalia electrosteel eastcool
	filver depoint barfab coral taksan hardstone akhavan datees steelalborz boger denpaser hakan`)

// ofOrigin reports whether a product's maker is known to be of the origin.
func ofOrigin(p *appliance.Product, origin string) bool {
	maker := p.MakerCode()
	return maker != "" && slices.Contains(iranian, maker) == (origin == "iranian")
}
