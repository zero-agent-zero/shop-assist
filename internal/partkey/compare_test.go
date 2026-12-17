package partkey

import (
	"slices"
	"testing"

	"shop-assist/internal/builder"
)

// Titles of Digikala and Technolife on 2026-12-16.
func TestCompare(t *testing.T) {
	cases := []struct {
		category builder.Category
		a, b     string
		want     Likeness
	}{
		{builder.Case, "کیس کامپیوتر گیمینگ فاطر مدل FG-730-B", "کیس کامپیوتر فاطر مدل FG-730B", Same},
		{builder.Case, "کیس کامپیوتر گیم دیاس مدل AURA GC2 ELITE", "کیس کامپیوتر گیم دیاس مدل AURA GC2 ELITE WH", Same},
		{builder.Case, "کیس کامپیوتر گیمینگ تسکو مدل GC4515 Odin", "کیس کامپیوتر گیمینگ تسکو مدل GC 4515 Odin White", Same},
		{builder.Case, "کیس کامپیوتر گیمینگ فاطر مدل FG-730-W", "کیس کامپیوتر فاطر مدل FG-730B", Unsure},
		{builder.Case, "کیس کامپیوتر گیمینگ گرین مدل ARIA", "گردنبند طلا 18 عیار زنانه مدوپد مدل arian", Different},
		{builder.Case, "کیس اوست مدل AQ15", "کیس فاطر مدل AQ15", Different},
		{builder.CPU, "پردازنده مرکزی اینتل مدل Core i3 12100F-Box", "پردازنده اینتل مدل Core i3 12100F Boxed", Same},
		{builder.CPU, "پردازنده مرکزی اینتل مدل Core i3 12100F-Box", "پردازنده اینتل مدل Core i3 12100F Tray", Different},
		{builder.CPU, "پردازنده اینتل مدل Core i7 14700 Tray", "پردازنده مرکزی اینتل مدل Core i7 14700K-Tray", Different},
		{builder.CPU, "پردازنده مرکزی اینتل مدل Pentium G4400", "پردازنده مرکزی اینتل سری Skylake مدل Pentium G4400 Tray", Unsure},
		{builder.Memory, "رم دسکتاپ 16 گیگابایتی کروشیال مدل CT16G4DFRA32A، نوع DDR4 با فرکانس 3200 مگاهرتز و تایمینگ CL22، ماژول U-DIMM با 288 پین و ولتاژ کاری 1.2 ولت", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 کروشیال مدل CT16G4DFRA32A ظرفیت 16 گیگابایت ", Same},
		{builder.Memory, "رم کامپیوتر جی‌اسکیل DDR4 تک کاناله 8 گیگابایت مدل AEGIS فرکانس 3200 مگاهرتز تایمینگ CL16 و ولتاژ کاری 1.35 ولت", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL16 جی اسکیل مدل Aegis ظرفیت 8 گیگابایت", Same},
		{builder.Memory, "رم دسکتاپ DDR4 دو کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت", Different},
		{builder.Memory, "رم لپ‌تاپ 8 گیگابایت گیل مدل Pristine، از نوع DDR4، تک‌کاناله با فرکانس 3200 مگاهرتز و تایمینگ CL22", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت", Different},
		{builder.Memory, "رم دسکتاپ 8 گیگابایت DDR5 کروشیال مدل CT8 با فرکانس 4800 مگاهرتز، تایمینگ CL40", "رم کامپیوتر DDR5 تک کاناله 4800 مگاهرتز کروشیال ظرفیت 8 گیگابایت", Unsure},
		{builder.Motherboard, "مادربرد ام اس آی مدل PRO H610M-S DDR4 II، فرم فاکتور mATX، سوکت Intel LGA 1700، دارای 2 اسلات رم DDR4، دارای 1 اسلات M.2، چیپست Intel H610", "مادربرد ام اس آی مدل PRO H610M-S DDR4 II", Same},
		{builder.Motherboard, "مادربرد ایسوس مدل TUF GAMING B760-PLUS WIFI", "مادربرد ایسوس مدل TUF GAMING B760-PLUS WIFI DDR5", Unsure},
		{builder.Motherboard, "مادربرد ایسوس مدل PRIME H610M-F D4", "مادربرد ایسوس مدل PRIME H610M-A WIFI D4", Different},
		{builder.Motherboard, "مادربرد گیگابایت مدل H610M K DDR4 rev. 1.0", "مادربرد گیگابایت مدل H610M K DDR4 (rev. 2.0)", Different},
		{builder.Power, "منبع تغذیه کامپیوتر 600 وات وات کولر مستر مدل Elite NEX W600 ", "منبع تغذیه کامپیوتر کولر مستر مدل Elite NEX W600 White", Same},
		{builder.Power, "منبع تغذیه کامپیوتر گیگابایت مدل P550SS ICE 550W 80 PLUS Silver", "منبع تغذیه سرور 550 وات وات گیگابایت مدل P550SS ICE ", Same},
		{builder.Power, "منبع تغذیه کامپیوتر اف اس پی مدل HYDRO G PRO 1000W ATX3", "پاور کامپیوتر اف اس پی مدل HYDRO G PRO 1000W", Unsure},
		{builder.Storage, "اس اس دی اینترنال PCIe Gen3 x4 لکسار مدل NM620 ظرفیت 512 گیگابایت", "هارد اس اس دی اینترنال لکسار مدل NM620 M.2 2280 ظرفیت 512 گیگابایت", Same},
		{builder.Storage, "اس اس دی اینترنال PCIe 4.0 لکسار مدل LNM610 PRO M.2 2280 Nvme ظرفیت 500 گیگابایت", "هارد اس اس دی اینترنال لکسار مدل NM610 Pro M.2 2280 ظرفیت 500 گیگابایت", Unsure},
		{builder.Storage, "اس اس دی اینترنال SATA III دیتا پلاس مدل SSD DATA PLUS DP800 120GB ظرفیت 120 گیگابایت", "هارد اس اس دی اینترنال دیتا پلاس مدل DP800 ظرفیت 120 گیگابایت", Same},
		{builder.Storage, "اس اس دی اینترنال SATA III ای دیتا مدل SU650 ظرفیت 256 گیگابایت", "هارد اس اس دی اینترنال ای دیتا مدل SU650 M.2 2280 ظرفیت 256 گیگابایت", Unsure},
		{builder.Storage, "هارد دیسک اینترنال وسترن دیجیتال مدل WD500 ظرفیت 500 گیگابایت", "هارد دیسک اینترنال وسترن دیجیتال مدل Blue WD5000 ظرفیت 500 گیگابایت", Different},
		{builder.Storage, "هارددیسک اینترنال وسترن دیجیتال مدل WD5003ABYX ظرفیت 500 گیگابایت", "هارد دیسک اینترنال استوک Open Box - وسترن دیجیتال مدل WD5003ABYX ظرفیت 500 گیگابایت", Different},
		// Production, 2026-12-18.
		{builder.Graphics, "کارت گرافیک ایسوس مدل Dual GeForce RTX™ 4060 OC Edition 8GB GDDR6", "کارت گرافیک ایسوس مدل Dual GeForce RTX 4060 OC Edition 8GB GDDR6", Same},
		{builder.Graphics, "کارت گرافیک ایسوس مدل Dual GeForce RTX™ 4060 OC Edition 8GB GDDR6", "کارت گرافیک ایسوس مدل Dual GeForce RTX 5050 OC 8GB GDDR6", Different},
		{builder.Storage, "هارد دیسک اینترنال توشیبا مدل S300 AI Surveillance ظرفیت 8 ترابایت", "هارددیسک اینترنال توشیبا مدل S300 Ai ظرفیت 8 ترابایت", Same},
		{builder.Storage, "هارد دیسک اینترنال توشیبا مدل S300 AI Surveillance ظرفیت 8 ترابایت", "هارد دیسک اینترنال توشیبا مدل S300 Pro ظرفیت 8 ترابایت", Different},
	}
	for _, c := range cases {
		a, b := Title{Fa: c.a}, Title{Fa: c.b}
		if got := Compare(c.category, a, b); got != c.want {
			t.Errorf("%q, %q = %v, want %v\n%+v\n%+v", c.a, c.b, got, c.want, read(c.category, a), read(c.category, b))
		}
		if x, y := Compare(c.category, a, b), Compare(c.category, b, a); x != y {
			t.Errorf("%q, %q: %v one way and %v the other", c.a, c.b, x, y)
		}
	}
}

func TestQueriesNameTheMakerAndModel(t *testing.T) {
	for _, c := range []struct {
		category builder.Category
		title    string
		want     []string
	}{
		{builder.Case, "کیس کامپیوتر گیمینگ فاطر مدل FG-718", []string{"کیس فاطر FG-718", "فاطر FG-718"}},
		{builder.Memory, "رم دسکتاپ 8 گیگابایت DDR5 کروشیال مدل CT8 با فرکانس 4800 مگاهرتز، تایمینگ CL40 و ولتاژ 1.1 ولت", []string{"رم کروشیال CT8 DDR5 4800 8 گیگابایت", "کروشیال CT8"}},
		{builder.CPU, "پردازنده اینتل مدل Core i7 14700 Tray", []string{"پردازنده اینتل i7 14700", "اینتل i7 14700"}},
		{builder.Motherboard, "مادربرد ایسوس مدل PRIME Z790-P D4", []string{"مادربرد ایسوس PRIME Z790-P D4", "ایسوس PRIME Z790-P D4"}},
		{builder.Power, "منبع تغذیه کامپیوتر 700W وات گرین مدل GP700A-UK EVO V3.1 (ATX 3.1)", []string{"منبع تغذیه گرین GP700A-UK EVO", "گرین GP700A-UK EVO"}},
	} {
		if got := Queries(c.category, Title{Fa: c.title}); !slices.Equal(got, c.want) {
			t.Errorf("%q: %q, want %q", c.title, got, c.want)
		}
	}
}

func TestKeyKeepsLaptopAndKitsApart(t *testing.T) {
	single := Key("memory", "", "", "رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت")
	for _, title := range []string{"رم لپ‌تاپ DDR4 تک کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت", "رم دسکتاپ DDR4 دو کاناله 3200 مگاهرتز CL22 گیل مدل Pristine ظرفیت 8 گیگابایت",
		"رم کامپیوتر DDR4 تک کاناله 3200 مگاهرتز CL22 کروشیال مدل Pristine ظرفیت 8 گیگابایت"} {
		if k := Key("memory", "", "", title); single == "" || k == single {
			t.Errorf("%q has the key %q too", title, k)
		}
	}
}
