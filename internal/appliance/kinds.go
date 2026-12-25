// Package appliance finds home appliances in the shops, shows one model once
// with every shop's price, and lines up models for comparison. Everything is
// read live: nothing here is stored, and no language model is asked. A model
// is the same product in two shops when its maker and model code agree.
package appliance

import (
	"regexp"
	"slices"
	"strings"
)

// Choice is one answer to a kind's sizing question. An appliance belongs to it
// when its size is within Min and Max (0: no bound).
type Choice struct {
	Code     string
	Queries  []string // what the shops are searched for
	Min, Max float64
	// has and not are words a title of the choice has one of, or none of, for
	// a kind that is chosen by its sort.
	has, not []string
}

// Kind is a sort of appliance.
type Kind struct {
	Code  string
	Query string // what the shops call it; also put before a visitor's words
	// names are how a title of the kind starts; accessories name it later.
	names []string
	size  *regexp.Regexp // its first group is the size
	// scale turns a size as shops write it into the kind's unit.
	scale   func(float64) float64
	slack   float64 // how far two shops' sizes of one model may be apart
	wide    bool    // its width is its longest side
	colours bool    // makers end the model code with the colour
	Choices []Choice
}

// Kinds are the appliances on offer, in the order shown.
var Kinds = []Kind{
	{
		Code: "refrigerator", Query: "یخچال فریزر", colours: true, slack: 2,
		names: []string{"یخچال", "ساید بای ساید", "فریزر"},
		size:  regexp.MustCompile(`(\d{1,2}(?:\.\d)?)\s*فوت`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"یخچال فریزر 14 فوت", "یخچال 9 فوت"}, Max: 15.9},
			{Code: "medium", Queries: []string{"یخچال فریزر 20 فوت", "یخچال فریزر 24 فوت"}, Min: 16, Max: 27.9},
			{Code: "large", Queries: []string{"یخچال فریزر ساید بای ساید", "یخچال فریزر دوقلو 40 فوت"}, Min: 28},
		},
	},
	{
		Code: "washer", Query: "ماشین لباسشویی", colours: true, slack: 0.6,
		names: []string{"ماشین لباسشویی", "لباسشویی"},
		size:  regexp.MustCompile(`(\d{1,2}(?:\.\d)?)\s*کیلو`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"ماشین لباسشویی 7 کیلویی", "ماشین لباسشویی 6 کیلویی"}, Max: 7.9},
			{Code: "medium", Queries: []string{"ماشین لباسشویی 8 کیلویی", "ماشین لباسشویی 9 کیلویی"}, Min: 8, Max: 9.9},
			{Code: "large", Queries: []string{"ماشین لباسشویی 10 کیلویی", "ماشین لباسشویی 12 کیلویی"}, Min: 10},
		},
	},
	{
		Code: "dishwasher", Query: "ماشین ظرفشویی", colours: true, slack: 1,
		names: []string{"ماشین ظرفشویی", "ظرفشویی"},
		size:  regexp.MustCompile(`(\d{1,2})\s*نفره`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"ماشین ظرفشویی رومیزی", "ماشین ظرفشویی 8 نفره"}, Max: 11},
			{Code: "medium", Queries: []string{"ماشین ظرفشویی 13 نفره", "ماشین ظرفشویی 14 نفره"}, Min: 12, Max: 14},
			{Code: "large", Queries: []string{"ماشین ظرفشویی 15 نفره", "ماشین ظرفشویی 16 نفره"}, Min: 15},
		},
	},
	{
		Code: "tv", Query: "تلویزیون", wide: true,
		names: []string{"تلویزیون"},
		size:  regexp.MustCompile(`(\d{2,3})\s*اینچ`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"تلویزیون 43 اینچ", "تلویزیون 32 اینچ"}, Max: 45},
			{Code: "medium", Queries: []string{"تلویزیون 50 اینچ", "تلویزیون 55 اینچ"}, Min: 46, Max: 57},
			{Code: "large", Queries: []string{"تلویزیون 65 اینچ", "تلویزیون 75 اینچ"}, Min: 58},
		},
	},
	{
		Code: "airconditioner", Query: "کولر گازی", wide: true,
		names: []string{"کولر گازی", "کولرگازی", "اسپلیت"},
		size:  regexp.MustCompile(`(?:^|[^\d])(9|12|18|24|30|32|36)\s*(?:000|هز\S*ار)`),
		scale: func(n float64) float64 { return n * 1000 },
		Choices: []Choice{
			{Code: "small", Queries: []string{"کولر گازی 12000", "کولر گازی 9000"}, Max: 13000},
			{Code: "medium", Queries: []string{"کولر گازی 18000", "کولر گازی 18 هزار"}, Min: 13001, Max: 20000},
			{Code: "large", Queries: []string{"کولر گازی 24000", "کولر گازی 30000"}, Min: 20001},
		},
	},
	{
		Code: "vacuum", Query: "جاروبرقی",
		names: []string{"جاروبرقی", "جارو برقی", "جارو شارژی", "جاروشارژی", "جارو رباتیک", "جارو ربات", "ربات جارو", "جارو عصایی"},
		// A vacuum cleaner is chosen by its sort, not by a size.
		Choices: []Choice{
			{Code: "canister", Queries: []string{"جاروبرقی"}, not: []string{"شارژی", "عصایی", "ایستاده", "ربات"}},
			{Code: "stick", Queries: []string{"جارو شارژی"}, has: []string{"شارژی", "عصایی", "ایستاده"}},
			{Code: "robot", Queries: []string{"جارو رباتیک"}, has: []string{"ربات"}},
		},
	},
	{
		Code: "microwave", Query: "مایکروویو", slack: 1,
		names: []string{"مایکروویو", "مایکروفر", "ماکروویو", "ماکروفر", "سولاردام"},
		size:  regexp.MustCompile(`(\d{2})\s*لیتر`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"مایکروویو 20 لیتر", "مایکروویو 25 لیتر"}, Max: 26},
			{Code: "medium", Queries: []string{"مایکروویو 28 لیتر", "مایکروویو 32 لیتر"}, Min: 27, Max: 35},
			{Code: "large", Queries: []string{"مایکروویو 42 لیتر", "مایکروویو 38 لیتر"}, Min: 36},
		},
	},
	{
		Code: "airfryer", Query: "سرخ کن بدون روغن", slack: 0.5,
		names: []string{"سرخ کن", "سرخکن", "هواپز"},
		size:  regexp.MustCompile(`(\d{1,2}(?:\.\d)?)\s*لیتر`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"سرخ کن بدون روغن 4 لیتر", "هواپز 5 لیتر"}, Max: 5.4},
			{Code: "medium", Queries: []string{"سرخ کن بدون روغن 6 لیتر", "هواپز 7 لیتر"}, Min: 5.5, Max: 7.9},
			{Code: "large", Queries: []string{"سرخ کن بدون روغن 9 لیتر", "هواپز 8 لیتر"}, Min: 8},
		},
	},
	{
		Code: "stove", Query: "اجاق گاز",
		names: []string{"اجاق گاز", "اجاق"},
		// Chosen by where it stands, not by a size.
		Choices: []Choice{
			{Code: "standing", Queries: []string{"اجاق گاز فردار", "اجاق گاز 5 شعله"}, not: builtInStove},
			{Code: "builtin", Queries: []string{"اجاق گاز صفحه ای", "اجاق گاز توکار"}, has: builtInStove},
		},
	},
	{
		Code: "ricecooker", Query: "پلوپز", slack: 0.5,
		names: []string{"پلوپز", "پلو پز"},
		size:  regexp.MustCompile(`(\d{1,2})\s*نفره`),
		Choices: []Choice{
			{Code: "small", Queries: []string{"پلوپز 4 نفره"}, Max: 5},
			{Code: "medium", Queries: []string{"پلوپز 8 نفره", "پلوپز 6 نفره"}, Min: 6, Max: 8},
			{Code: "large", Queries: []string{"پلوپز 10 نفره", "پلوپز 12 نفره"}, Min: 9},
		},
	},
	{
		Code: "teamaker", Query: "چای ساز",
		names: []string{"چای ساز", "چایساز"},
		Choices: []Choice{
			{Code: "stacked", Queries: []string{"چای ساز روی هم"}, not: []string{"کنار هم"}},
			{Code: "beside", Queries: []string{"چای ساز کنار هم"}, has: []string{"کنار هم"}},
		},
	},
	{
		Code: "iron", Query: "اتو بخار",
		names: []string{"اتو", "بخارگر"},
		Choices: []Choice{
			{Code: "steam", Queries: []string{"اتو بخار"}, not: []string{"بخارگر", "مخزن دار", "ایستاده"}},
			{Code: "steamer", Queries: []string{"بخارگر", "اتو مخزن دار"}, has: []string{"بخارگر", "مخزن دار", "ایستاده"}},
		},
	},
}

// builtInStove are words of a stove that is set into, or on, the worktop.
var builtInStove = []string{"صفحه ای", "توکار", "رومیزی"}

// Find returns the kind with the code.
func Find(code string) (Kind, bool) {
	for _, k := range Kinds {
		if k.Code == code {
			return k, true
		}
	}
	return Kind{}, false
}

// Choice returns the kind's choice with the code.
func (k Kind) Choice(code string) (Choice, bool) {
	for _, c := range k.Choices {
		if c.Code == code {
			return c, true
		}
	}
	return Choice{}, false
}

// holds reports whether a product belongs to the choice. One whose size no shop
// names may, so it stays.
func (c Choice) holds(p *Product) bool {
	if p.Size > 0 && (c.Min > 0 && p.Size < c.Min || c.Max > 0 && p.Size > c.Max) {
		return false
	}
	names := func(words []string) bool {
		return slices.ContainsFunc(p.Offers, func(o Offer) bool {
			title := plain(o.Title)
			return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(title, w) })
		})
	}
	return (c.has == nil || names(c.has)) && !names(c.not)
}

// makers are the brands of appliances sold in Iran as titles write them, the
// Persian name first. The longer of two names that share words comes first.
var makers = []struct{ fa, en string }{
	{"ایکس ویژن", "xvision"}, {"جی پلاس", "gplus"}, {"ال جی", "lg"}, {"سامسونگ", "samsung"}, {"سام", "sam"},
	{"اسنوا", "snowa"}, {"دوو", "daewoo"}, {"پاکشوما", "pakshoma"}, {"بوش", "bosch"}, {"سونی", "sony"},
	{"هایسنس", "hisense"}, {"تی سی ال", "tcl"}, {"شیائومی", "xiaomi"}, {"توشیبا", "toshiba"}, {"پاناسونیک", "panasonic"},
	{"فیلیپس", "philips"}, {"گوسونیک", "gosonic"}, {"پارس خزر", "parskhazar"}, {"دیپوینت", "depoint"}, {"امرسان", "emersun"},
	{"هیمالیا", "himalia"}, {"الکترواستیل", "electrosteel"}, {"ایستکول", "eastcool"}, {"فیلور", "filver"}, {"کلور", "clever"},
	{"بست", "beast"}, {"جنرال", "general"}, {"گرین", "green"}, {"نکسار", "nexar"}, {"زانتی", "zanti"}, {"ایوولی", "evvoli"},
	{"نیکای", "nikai"}, {"میدیا", "midea"}, {"بیسل", "bissell"}, {"روسو", "russo"}, {"سونیفر", "sonifer"}, {"دسینی", "dessini"},
	{"آزتک", "aztech"}, {"سایا", "saya"}, {"فارموکس", "farmox"}, {"هایبورگ", "hyborg"}, {"نینجا", "ninja"}, {"دلونگی", "delonghi"},
	{"تفال", "tefal"}, {"کنوود", "kenwood"}, {"آبسال", "absal"}, {"ارج", "arj"}, {"زیرووات", "zerowatt"}, {"هاردستون", "hardstone"},
	{"گرنیه", "granie"}, {"مجیک", "magic"}, {"کرال", "coral"}, {"کروپ", "crop"}, {"مدیا", "midea"}, {"دیاموند", "diamond"},
	{"نوا", "nova"}, {"مباشی", "mebashi"}, {"تکنو", "techno"}, {"اوجنرال", "ogeneral"}, {"ویستا", "vista"}, {"یونیک", "unique"},
	{"یوفی", "eufy"}, {"رویداک", "roidmi"}, {"دریمی", "dreame"}, {"روبوراک", "roborock"}, {"دایسون", "dyson"}, {"برفاب", "barfab"},
	{"سیلور", "silver"}, {"بکو", "beko"}, {"زیگما", "zigma"}, {"وستینگهاوس", "westinghouse"}, {"گاسونیک", "gosonic"},
	{"اینوا", "innova"}, {"الکترولوکس", "electrolux"}, {"استیلون", "stilon"}, {"تکسان", "taksan"},
	{"اخوان", "akhavan"}, {"داتیس", "datees"}, {"استیل البرز", "steelalborz"}, {"بوگر", "boger"}, {"دنپاسر", "denpaser"},
	{"هاکان", "hakan"}, {"پرایم", "prime"}, {"میگل", "migel"}, {"فلر", "feller"}, {"گلدن کیچن", "goldenkitchen"}, {"ژانومه", "janome"},
	{"اوژن", "eugene"}, {"بگسی", "begasi"}, {"مه پویا", "mahpooya"}, {"نورا", "nora"},
}
