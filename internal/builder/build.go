package builder

import "time"

type SelectionInput struct {
	Selection
	PriceEdited bool `json:"priceEdited,omitempty"`
}

type BuildInput struct {
	Name       string           `json:"name"`
	Selections []SelectionInput `json:"selections"`
}

type Summary struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	UpdatedAt     time.Time `json:"updatedAt"`
	TotalTomans   int64     `json:"totalTomans"`
	MissingPrices int       `json:"missingPrices"`
}

type Build struct {
	Summary
	Selections []Selection `json:"selections"`
	Checks     []Check     `json:"checks"`
}
