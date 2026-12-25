package appliance

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"shop-assist/internal/shop"
)

// Fact is one line of a comparison: a code the page has a name for, and the
// shop's own value.
type Fact struct {
	Code  string `json:"code"`
	Value string `json:"value"`
}

// Dimensions are in centimetres; 0 is not known.
type Dimensions struct {
	Width  float64 `json:"width,omitempty"`
	Height float64 `json:"height,omitempty"`
	Depth  float64 `json:"depth,omitempty"`
}

// factNames lists what the shops call each line, in the order compared. A
// name matches the start of a row's title.
var factNames = []struct {
	code  string
	names []string
}{
	{"capacity", []string{"گنجایش کل به فوت", "ظرفیت شست", "ظرفیت به لیتر", "ظرفیت مخزن", "محدوده ظرفیت سرمایش", "ظرفیت", "گنجایش کل", "گنجایش", "حجم مخزن", "اندازه صفحه", "سایز صفحه", "ظرفیت سرمایش"}},
	{"energy", []string{"رده مصرف انرژی", "گرید انرژی", "نمودار مصرف انرژی", "رده انرژی", "برچسب انرژی", "گرید مصرف انرژی"}},
	{"type", []string{"نوع یخچال فریزر", "نوع ماشین", "نوع دستگاه", "نوع جارو", "نوع کولر", "تکنولوژی صفحه", "نوع پنل"}},
	{"resolution", []string{"کیفیت تصویر", "رزولوشن", "وضوح تصویر"}},
	{"refresh", []string{"حداکثر نرخ به‌روزرسانی", "نرخ به‌روزرسانی"}},
	{"inverter", []string{"فناوری اینورتر", "عملکرد موتور"}},
	{"power", []string{"توان مصرفی", "قدرت موتور", "توان", "حداکثر توان"}},
	{"motor", []string{"نوع موتور"}},
	{"spin", []string{"سرعت چرخش"}},
	{"programs", []string{"تعداد برنامه"}},
	{"noise", []string{"میزان صدا", "سطح صدا", "میزان سر و صدا", "حداکثر میزان صدا", "میزان نویز"}},
	{"frost", []string{"بدون برفک", "نوع مقاومت در برابر برفک"}},
	{"width", []string{"پهنا", "عرض"}},
	{"height", []string{"ارتفاع"}},
	{"depth", []string{"عمق"}},
	{"measures", []string{"ابعاد تلویزیون با پایه", "ابعاد پنل", "ابعاد یونیت داخلی", "ابعاد"}},
	{"weight", []string{"وزن"}},
}

var (
	energyRe = regexp.MustCompile(`(?i)(\+*)\s*([a-g])\s*(\+*)`)
	numberRe = regexp.MustCompile(`\d+(?:\.\d+)?`)
)

// facts picks the lines a comparison shows out of the shops' tables, the first
// table that has one giving its value.
func (k Kind) facts(tables ...[]shop.SpecRow) ([]Fact, Dimensions) {
	var out []Fact
	var d Dimensions
	for _, f := range factNames {
		value := find(tables, f.names)
		if value == "" {
			continue
		}
		switch f.code {
		case "energy":
			// Right-to-left tables write A+++ as "+++A".
			m := energyRe.FindStringSubmatch(value)
			if m == nil {
				continue
			}
			value = strings.ToUpper(m[2]) + m[1] + m[3]
		case "width":
			d.Width = centimetres(value)
		case "height":
			d.Height = centimetres(value)
		case "depth":
			d.Depth = centimetres(value)
		case "measures":
			// A television or a wall unit is widest, then high, then deep,
			// whichever order the shop wrote. No other kind can be told so.
			if n := numberRe.FindAllString(value, -1); k.wide && len(n) == 3 && d == (Dimensions{}) {
				unit := value[strings.LastIndex(value, n[2])+len(n[2]):]
				sides := []float64{centimetres(n[0] + unit), centimetres(n[1] + unit), centimetres(n[2] + unit)}
				slices.Sort(sides)
				d = Dimensions{Width: sides[2], Height: sides[1], Depth: sides[0]}
			}
		}
		out = append(out, Fact{f.code, value})
	}
	return out, d
}

func find(tables [][]shop.SpecRow, names []string) string {
	for _, rows := range tables {
		for _, name := range names {
			for _, row := range rows {
				title := plain(row.Title)
				if strings.HasPrefix(title, plain(name)) && !strings.Contains(title, "باتری") && !strings.Contains(title, "خروجی") && strings.TrimSpace(row.Value) != "" {
					return plain(row.Value)
				}
			}
		}
	}
	return ""
}

// centimetres reads a length; one written in millimetres or metres is turned
// into centimetres, and a range counts as its largest value.
func centimetres(value string) float64 {
	var most float64
	for _, n := range numberRe.FindAllString(value, -1) {
		if v, err := strconv.ParseFloat(n, 64); err == nil {
			most = max(most, v)
		}
	}
	switch {
	case strings.Contains(value, "میلی"):
		most /= 10
	case strings.Contains(value, "متر") && !strings.Contains(value, "سانتی"):
		most *= 100
	}
	// Shops also write lengths no appliance has, such as a fridge 370 cm high;
	// those are not known rather than compared with someone's kitchen.
	if most < 2 || most > 250 {
		return 0
	}
	return most
}
