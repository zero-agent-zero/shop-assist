package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// technolifeDown is a search keyword that makes the fake Technolife answer
// 500, so tests can see the other shops' results survive.
const technolifeDown = "technolife-down"

// technolifeItem is one Technolife listing. A search finds it when the query
// contains match (lower case); prices are in tomans.
type technolifeItem struct {
	code, name, model, match string
	price                    int64
	specs                    [][2]string
}

// technolifeItems holds one graphics card Digikala's fixtures also sell, at a
// lower price, one case only Technolife sells, and both of Digikala's cases.
var technolifeItems = []technolifeItem{
	{
		code: "TLP-40000071", match: "dual geforce rtx 4060",
		name:  "کارت گرافیک ایسوس مدل Dual GeForce RTX 4060 OC 8GB",
		model: "ASUS Dual GeForce RTX 4060 OC 8GB Graphics Card",
		price: 23_000_000,
		specs: [][2]string{{"پردازنده گرافیکی", "GeForce RTX 4060"}, {"حافظه", "8 گیگابایت GDDR6"}},
	},
	{
		code: "TLP-40000080", match: "h7 flow",
		name:  "کیس کامپیوتر ان زی ایکس تی مدل H7 Flow",
		model: "NZXT H7 Flow Computer Case",
		price: 6_000_000,
		specs: [][2]string{{"فرم فاکتور", "ATX"}},
	},
	// Digikala's title of this case names its colour (whiteCaseSearch).
	{
		code: "TLP-81967", match: "starker air",
		name:  "کیس کامپیوتر ای دیتا ایکس پی جی مدل STARKER AIR C",
		price: 27_790_000,
		specs: [][2]string{{"فرم فاکتور", "ATX"}},
	},
	// No price: out of stock (soldOutCase).
	{
		code: "TLP-40000530", match: soldOutCase,
		name:  "کیس کامپیوتر فاطر مدل FG-530",
		specs: [][2]string{{"فرم فاکتور", "ATX"}},
	},
	// Digikala's two cases, cheaper here. A general search for cases does not
	// list them, only their own names do, as on the real site.
	{
		code: "TLP-40000011", match: "lancool 216",
		// Digikala writes "کیس گیمینگ … Lancool 216": one model, split elsewhere.
		name:  "کیس کامپیوتر لیان لی مدل LANCOOL-216",
		price: 3_200_000,
		specs: [][2]string{{"فرم فاکتور", "ATX"}},
	},
	{
		code: "TLP-40000012", match: "pop air",
		name:  "کیس فرکتال دیزاین مدل Pop Air",
		price: 3_900_000,
		specs: [][2]string{{"فرم فاکتور", "ATX"}},
	},
}

// technolifeBrands is each category page's brand filter, by path ending.
var technolifeBrands = map[string][]string{
	"/pc-ram":          {"Apacer", "Geil", "Gloway", "HyperX", "Klevv", "Lexar", "NeoForza", "Patriot", "PNY", "Samsung", "TwinMOS"},
	"/gpu":             {"ASUS", "Zotac"},
	"/power-supply":    {"Green", "DeepCool"},
	"/pc-case":         {"Green", "Nzxt"},
	"/cpu-cooling-fan": {"DeepCool"},
}

// serveTechnolife answers like technolife.com: HTML whose __NEXT_DATA__
// script holds the page's data.
func serveTechnolife() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /product/list/search", func(w http.ResponseWriter, r *http.Request) {
		query := strings.ToLower(r.URL.Query().Get("keywords"))
		if strings.Contains(query, technolifeDown) {
			http.Error(w, "internal error", http.StatusInternalServerError)
			return
		}
		results := []any{}
		for _, it := range technolifeItems {
			if strings.Contains(query, it.match) && atoi(r.URL.Query().Get("page")) <= 1 {
				results = append(results, map[string]any{"code": it.code, "name": it.name,
					"normal_price": it.price, "discounted_price": it.price, "available": 1})
			}
		}
		// The site holds its first page as a list of pages, and a later one as
		// the results themselves.
		data := map[string]any{"results": results}
		if atoi(r.URL.Query().Get("page")) <= 1 {
			data = map[string]any{"pages": []any{data}}
		}
		writeNextData(w, map[string]any{"props": map[string]any{"pageProps": map[string]any{"dehydratedState": map[string]any{
			"queries": []any{map[string]any{
				"queryKey": []any{"search", map[string]any{"text": query}},
				"state":    map[string]any{"data": data},
			}},
		}}}})
	})
	mux.HandleFunc("GET /category/pc-equipment/", func(w http.ResponseWriter, r *http.Request) {
		// Memory's list is long, so tests can search and unfold one.
		items := []any{}
		for suffix, names := range technolifeBrands {
			if !strings.HasSuffix(r.URL.Path, suffix) {
				continue
			}
			for _, name := range names {
				items = append(items, map[string]string{"enName": name, "name": name})
			}
		}
		writeNextData(w, map[string]any{"props": map[string]any{"pageProps": map[string]any{"dehydratedState": map[string]any{
			"queries": []any{map[string]any{
				"queryKey": []any{"content", map[string]any{"query": map[string]any{"__name": "get_menu_filters"}}},
				"state": map[string]any{"data": map[string]any{"page_filters": []any{
					map[string]any{"title": "برندها", "items": items},
				}}},
			}},
		}}}})
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		id, ok := strings.CutPrefix(r.URL.Path, "/product-")
		if !ok {
			http.NotFound(w, r)
			return
		}
		code := "TLP-" + id
		for _, it := range technolifeItems {
			if it.code != code {
				continue
			}
			info := []any{}
			for _, row := range it.specs {
				info = append(info, map[string]string{"item": row[0], "value": row[1]})
			}
			writeNextData(w, map[string]any{"props": map[string]any{"pageProps": map[string]any{
				"TLPCode": code,
				"dehydratedState": map[string]any{"queries": []any{map[string]any{
					"queryKey": []any{"content", map[string]any{"query": map[string]any{"__name": "get_product_page"}}, map[string]any{"code": code}},
					"state": map[string]any{"data": map[string]any{
						"product_info": map[string]any{"code": code, "title": it.name, "model": it.model, "is_available": true},
						"seller_items_component": []any{map[string]any{"seller_items": []any{
							map[string]any{"seller": "فروشنده", "price": it.price, "discounted_price": it.price, "available": 1},
						}}},
						"configurations_component": []any{map[string]any{"title": "مشخصات کلی", "info": info}},
					}},
				}}},
			}}})
			return
		}
		http.NotFound(w, r)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	return logRequests(mux)
}

func writeNextData(w http.ResponseWriter, data any) {
	body, _ := json.Marshal(data)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprintf(w, `<html><head><script id="__NEXT_DATA__" type="application/json">%s</script></head><body></body></html>`, body)
}
