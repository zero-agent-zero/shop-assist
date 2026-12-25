package main

import (
	"encoding/json"
	"fmt"
	"strings"
)

// applianceWords are the words an appliance search names; applianceItems are
// what the fake Digikala lists for them.
var applianceWords = []string{"لباسشویی", "یخچال"}

// applianceWord is the one of applianceWords that a search names, or "".
func applianceWord(query string) string {
	for _, word := range applianceWords {
		if strings.Contains(query, word) {
			return word
		}
	}
	return ""
}

type applianceItem struct {
	id     int64
	title  string
	tomans int64 // 0: out of stock
	specs  [][2]string
}

// The first is sold by the fake Technolife too, for less, under a title a
// search for its own model alone finds. The third is no washing machine.
var applianceItems = []applianceItem{
	{60000001, "ماشین لباسشویی 9 کیلوگرم اتوماتیک دوو مدل LM-9120W", 120_000_000,
		[][2]string{{"ظرفیت", "9 کیلوگرم"}, {"گرید انرژی", "+++A"}, {"عرض", "60 سانتی‌متر"}, {"ارتفاع", "85 سانتی‌متر"}, {"عمق", "55 سانتی‌متر"}}},
	{60000002, "ماشین لباسشویی 8 کیلوگرم بوش مدل WAN24200ME", 200_000_000,
		[][2]string{{"ظرفیت", "8 کیلوگرم"}, {"گرید انرژی", "+++A"}, {"عرض", "59.8 سانتی‌متر"}}},
	{60000003, "شلنگ تخلیه ماشین لباسشویی مدل X1", 150_000, nil},
	{60000004, "ماشین لباسشویی 9 کیلوگرم اسنوا مدل SWM-F92W", 0, nil},
	{60000011, "یخچال فریزر 24 فوت دوو مدل D4BF-1024", 140_000_000, [][2]string{{"عرض", "70 سانتی‌متر"}}},
	{60000012, "یخچال فریزر 26 فوت بوش مدل KGN56-LW30", 170_000_000, nil},
	{60000013, "یخچال فریزر 20 فوت اسنوا مدل SN5-0200", 110_000_000, nil},
	// Far below the going price: never suggested in a set.
	{60000014, "یخچال فریزر 20 فوت مدل MINI-1000", 9_000_000, nil},
}

var technolifeWasher = technolifeItem{
	code: "TLP-60000001", match: "lm-9120w",
	name:  "ماشین لباسشویی دوو 9 کیلویی مدل LM9120W",
	price: 115_000_000,
	specs: [][2]string{{"وزن", "62 کیلوگرم"}},
}

func init() { technolifeItems = append(technolifeItems, technolifeWasher) }

func (it applianceItem) product() map[string]any {
	p := map[string]any{"id": it.id, "title_fa": it.title, "status": "out_of_stock",
		"url": map[string]any{"uri": fmt.Sprintf("/product/dkp-%d/", it.id)}}
	if it.tomans > 0 {
		p["status"] = "marketable"
		p["default_variant"] = map[string]any{"price": map[string]any{"selling_price": it.tomans * 10}}
	}
	attributes := []any{}
	for _, row := range it.specs {
		attributes = append(attributes, map[string]any{"title": row[0], "values": []string{row[1]}})
	}
	p["specifications"] = []any{map[string]any{"title": "مشخصات", "attributes": attributes}}
	return p
}

// applianceSearch answers a search for one of applianceWords: a model's own
// name finds only that one.
func applianceSearch(query string) []byte {
	items := []any{}
	word := applianceWord(query)
	for _, it := range applianceItems {
		if !strings.Contains(it.title, word) {
			continue
		}
		model := it.title[strings.LastIndex(it.title, " ")+1:]
		if named := strings.ContainsAny(query, "-") || strings.Contains(query, "WAN"); !named || strings.Contains(query, model) {
			items = append(items, map[string]any{"type": "product", "data": it.product()})
		}
	}
	body, _ := json.Marshal(map[string]any{"status": 200, "data": map[string]any{"widgets": []any{
		map[string]any{"type": "vertical_product_listing", "data": map[string]any{"total_hits": len(items), "widgets": items}},
	}}})
	return body
}

func installAppliances(products map[int64][]byte) {
	for _, it := range applianceItems {
		products[it.id], _ = json.Marshal(map[string]any{"status": 200, "data": map[string]any{"product": it.product()}})
	}
}

// setReply picks the second candidate of every kind of a home set, or the only one.
func setReply(user string) string {
	var payload struct {
		Kinds map[string]struct {
			Candidates []struct {
				ID string `json:"id"`
			} `json:"candidates"`
		} `json:"kinds"`
	}
	_ = json.Unmarshal([]byte(user), &payload)
	picks, why := map[string]string{}, map[string]string{}
	for kind, list := range payload.Kinds {
		if n := len(list.Candidates); n > 0 {
			picks[kind], why[kind] = list.Candidates[min(1, n-1)].ID, "به خانه‌ات می‌خورد"
		}
	}
	body, _ := json.Marshal(map[string]any{"picks": picks, "why": why})
	return string(body)
}
