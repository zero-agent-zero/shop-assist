package builder

import "time"

type SelectionInput struct {
	Selection
	PriceEdited bool `json:"priceEdited,omitempty"`
}

type BuildInput struct {
	Name         string           `json:"name"`
	BudgetTomans *int64           `json:"budgetTomans,omitempty"`
	Selections   []SelectionInput `json:"selections"`
	// Schema is 2 from clients that know about several drives and a RAM
	// count; older clients omit it.
	Schema int `json:"schema,omitempty"`
}

type Summary struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	UpdatedAt     time.Time      `json:"updatedAt"`
	TotalTomans   int64          `json:"totalTomans"`
	MissingPrices int            `json:"missingPrices"`
	BudgetTomans  *int64         `json:"budgetTomans"`
	PartCount     int            `json:"partCount"`
	Shared        bool           `json:"shared"`
	Prices        PriceBreakdown `json:"prices"`
}

type Build struct {
	Summary
	ShareToken string         `json:"shareToken,omitempty"`
	Selections []Selection    `json:"selections"`
	Checks     []Check        `json:"checks"`
	Power      *PowerEstimate `json:"power,omitempty"`
}

// SharedBuild is the public, read-only view of a build behind a share link.
// It never exposes the owner or the private build ID.
type SharedBuild struct {
	Name          string         `json:"name"`
	UpdatedAt     time.Time      `json:"updatedAt"`
	TotalTomans   int64          `json:"totalTomans"`
	MissingPrices int            `json:"missingPrices"`
	BudgetTomans  *int64         `json:"budgetTomans"`
	Selections    []Selection    `json:"selections"`
	Checks        []Check        `json:"checks"`
	Power         *PowerEstimate `json:"power,omitempty"`
	Prices        PriceBreakdown `json:"prices"`
}

func (b Build) Public() SharedBuild {
	return SharedBuild{
		Name: b.Name, UpdatedAt: b.UpdatedAt, TotalTomans: b.TotalTomans, MissingPrices: b.MissingPrices,
		BudgetTomans: b.BudgetTomans, Selections: b.Selections, Checks: b.Checks, Power: b.Power, Prices: b.Prices,
	}
}
