package specread

import (
	"context"
	"maps"
	"slices"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
	"shop-assist/internal/specparse"
)

// Missing lists the fields the category still needs, in prompt order.
func Missing(category builder.Category, specs builder.Specs) []string {
	have := fieldsOf(specs)
	return slices.DeleteFunc(specparse.Needed(category), func(field string) bool {
		return slices.Contains(have, field)
	})
}

func fieldsOf(specs builder.Specs) []string {
	have := builder.PresentFields(specs)
	if specs.IntegratedGraphics != nil {
		return append(have, "integratedGraphics")
	}
	return have
}

func intersection(fields, wanted []string) []string {
	var common []string
	for _, field := range fields {
		if slices.Contains(wanted, field) {
			common = append(common, field)
		}
	}
	return common
}

func (r *Result) setSources(fields []string, source string) {
	if len(fields) == 0 {
		return
	}
	if r.FieldSources == nil {
		r.FieldSources = make(map[string]string, len(fields))
	}
	for _, field := range fields {
		r.FieldSources[field] = source
	}
}

func aiFieldsOf(res Result) []string {
	var ai []string
	for _, field := range builder.PresentFields(res.Specs) {
		if source := res.FieldSources[field]; source == "table" || source == "web" {
			ai = append(ai, field)
		}
	}
	return ai
}

// Preview returns stored specs and any additional fields Go can read.
// It uses no model quota.
func (r *Reader) Preview(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error)) (Result, error) {
	res, title, err := r.preview(ctx, ref, category, load)
	if err == nil && res.MatchesCategory && len(Missing(category, res.Specs)) > 0 && r.o.Web != nil {
		// Look the gaps up in the background, so the next interview finds them.
		r.deferWeb(webJob{ref: ref, category: category, title: title, result: res})
	}
	return res, err
}

// preview is Preview without the lookup; it also returns the listing's title.
func (r *Reader) preview(ctx context.Context, ref shop.Ref, category builder.Category,
	load func(context.Context) (shop.ProductSpecs, error)) (Result, string, error) {
	res, title, ok := r.cached(ctx, ref, category)
	if ok {
		res = fromTitle(category, title, res)
		res = r.fromChip(ctx, category, title, res)
	}
	if ok && (!res.MatchesCategory || len(Missing(category, res.Specs)) == 0) {
		return res, title, nil
	}
	ctx, cancel := context.WithTimeout(ctx, r.o.LoadTimeout)
	defer cancel()
	table, err := load(ctx)
	if err != nil {
		return res, title, err
	}
	parsed, have := specparse.Parse(category, table.Rows)
	res.setSources(intersection(have, Missing(category, res.Specs)), "parsed")
	res.Specs = fillGaps(res.Specs, parsed)
	res.MatchesCategory = true
	if table.Title == "" {
		table.Title = title
	}
	res = fromTitle(category, table.Title, res)
	res = r.fromChip(ctx, category, table.Title, res)
	if len(fieldsOf(res.Specs)) > 0 {
		if row := r.cacheRow(ref, category, res, "go", table); row != nil {
			r.save(ctx, *row)
		}
	}
	return res, table.Title, nil
}

// fromTitle fills gaps with what the title fixes: a board's chipset and a CPU's
// family name their socket. A board's size in its name counts before a shop's
// table, which may say ATX of a micro-ATX board. No model call is made.
func fromTitle(category builder.Category, title string, res Result) Result {
	if !res.MatchesCategory || title == "" {
		return res
	}
	named := specparse.FromTitle(category, title)
	if named.FormFactor != "" && res.Specs.FormFactor != named.FormFactor {
		res.Specs.FormFactor = ""
	}
	added := intersection(fieldsOf(named), Missing(category, res.Specs))
	if len(added) == 0 {
		return res
	}
	res.Specs = fillGaps(res.Specs, named)
	res.FieldSources = maps.Clone(res.FieldSources)
	res.setSources(added, "parsed")
	return res
}
