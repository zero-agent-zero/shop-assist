package technolife

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"shop-assist/internal/shop"
)

const categoryRoot = "/category/pc-equipment/"

// brandPages is, per part, the category page whose brand filter lists its makers.
var brandPages = map[string]string{
	shop.PartMotherboard: "pc-part/motherboard",
	shop.PartMemory:      "pc-part/pc-ram",
	shop.PartSSD:         "storage-devices/hard-drive/ssd",
	shop.PartHDD:         "storage-devices/hard-drive/hdd/internal-hard-disk",
	shop.PartGraphics:    "pc-part/gpu",
	shop.PartPower:       "pc-part/power-supply",
	shop.PartCase:        "pc-part/pc-case",
	shop.PartCooler:      "pc-part/pc-cooling/cpu-cooling-fan",
}

// brandFilter is the title of the brand group among a page's filters.
const brandFilter = "برندها"

// Brands lists the makers a part's category page offers to filter by.
func (c *Client) Brands(ctx context.Context, part string) ([]shop.Brand, error) {
	path, ok := brandPages[part]
	if !ok {
		return nil, nil
	}
	d, err := c.data(ctx, categoryRoot+path)
	if err != nil {
		return nil, err
	}
	raw, ok := d.queryData(func(k []json.RawMessage) bool { return isQuery(k, "get_menu_filters") })
	var data struct {
		PageFilters []struct {
			Title string `json:"title"`
			Items []struct {
				Name   string `json:"name"`
				EnName string `json:"enName"`
			} `json:"items"`
		} `json:"page_filters"`
	}
	if !ok || json.Unmarshal(raw, &data) != nil {
		return nil, fmt.Errorf("%w: no brand filter in page", shop.ErrUnavailable)
	}
	var out []shop.Brand
	for _, filter := range data.PageFilters {
		if filter.Title != brandFilter {
			continue
		}
		for _, item := range filter.Items {
			// Search pages add a count: "ایسوس (197)".
			name, _, _ := strings.Cut(item.Name, " (")
			out = append(out, shop.Brand{Name: item.EnName, NameFa: name})
		}
	}
	return out, nil
}
