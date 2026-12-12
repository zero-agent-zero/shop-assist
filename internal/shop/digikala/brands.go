package digikala

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"

	"shop-assist/internal/shop"
)

// brandSearches is, per part, a search and the category it is limited to.
// Without the category the brand filter names every maker the words match.
var brandSearches = map[string]struct {
	query    string
	category int
}{
	shop.PartMotherboard: {"مادربرد", 6888},
	shop.PartMemory:      {"رم کامپیوتر", 209},
	shop.PartSSD:         {"اس اس دی", 69},
	shop.PartHDD:         {"هارد دیسک اینترنال", 210},
	shop.PartGraphics:    {"کارت گرافیک", 208},
	shop.PartPower:       {"پاور کامپیوتر", 6958},
	shop.PartCase:        {"کیس کامپیوتر", 6923},
	shop.PartCooler:      {"خنک کننده پردازنده", 5888},
}

// Brands lists the makers Digikala's brand filter offers for a part.
func (c *Client) Brands(ctx context.Context, part string) ([]shop.Brand, error) {
	search, ok := brandSearches[part]
	if !ok {
		return nil, nil
	}
	var body searchBody
	q := url.Values{"q": {search.query}, "page": {"1"}, "categories[0]": {strconv.Itoa(search.category)}}
	if err := c.get(ctx, searchPath+"?"+q.Encode(), &body); err != nil {
		return nil, err
	}
	var out []shop.Brand
	for _, w := range body.Data.Widgets {
		for _, iw := range w.Data.Widgets {
			var data struct {
				Filters struct {
					Brands struct {
						Options []struct {
							TitleEn string `json:"title_en"`
							TitleFa string `json:"title_fa"`
						} `json:"options"`
					} `json:"brands"`
				} `json:"filters"`
			}
			// Widgets without a filter do not decode into this shape.
			if json.Unmarshal(iw.Data, &data) != nil {
				continue
			}
			for _, o := range data.Filters.Brands.Options {
				out = append(out, shop.Brand{Name: o.TitleEn, NameFa: o.TitleFa})
			}
		}
	}
	return out, nil
}
