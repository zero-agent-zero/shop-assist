package specparse

import (
	"reflect"
	"testing"

	"shop-assist/internal/builder"
)

func TestFromTitle(t *testing.T) {
	yes, no := true, false
	cases := []struct {
		category builder.Category
		title    string
		socket   string
		memory   string
		graphics *bool
	}{
		{builder.Motherboard, "مادربرد ایسوس مدل TUF GAMING B760-PLUS WIFI", "LGA1700", "", nil},
		{builder.Motherboard, "مادربرد فاطر مدل H610M-K DDR4", "LGA1700", "DDR4", nil},
		{builder.Motherboard, "مادربرد ایسوس مدل PRIME H610M-A D5", "LGA1700", "DDR5", nil},
		{builder.Motherboard, "مادربرد ام اس آی مدل PRO B650M-A WIFI", "AM5", "DDR5", nil},
		{builder.Motherboard, "مادربرد گیگابایت مدل B450M DS3H V2", "AM4", "DDR4", nil},
		{builder.Motherboard, "مادربرد ایسوس مدل H۵۱۰M-K", "LGA1200", "DDR4", nil},
		{builder.Motherboard, "مادربرد مدل B450 / B650", "", "", nil}, // two platforms
		{builder.Motherboard, "مادربرد ایسوس مدل ROG STRIX", "", "", nil},
		{builder.Case, "کیس ان زد ایکس تی مدل H510", "", "", nil}, // a case, not a chipset
		{builder.CPU, "پردازنده مرکزی اینتل سری Ivy Bridge مدل Core i5-3470", "LGA1155", "", &yes},
		{builder.CPU, "پردازنده اینتل مدل Core i3 12100F Tray", "LGA1700", "", &no},
		{builder.CPU, "پردازنده مرکزی اینتل مدل Core i5 13400-Tray", "LGA1700", "", &yes},
		{builder.CPU, "Intel Core i7-14700K", "LGA1700", "", &yes},
		{builder.CPU, "Intel Core i9-10900X", "", "", nil},
		{builder.CPU, "Intel Core i7-12700H", "", "", nil}, // laptop
		{builder.CPU, "Intel Core Ultra 7 265KF", "LGA1851", "", &no},
		{builder.CPU, "پردازنده ای ام دی مدل Ryzen 5 5600X", "AM4", "", &no},
		{builder.CPU, "پردازنده ای ام دی مدل Ryzen 5 5600G", "AM4", "", &yes},
		{builder.CPU, "AMD Ryzen 7 7800X3D", "AM5", "", &yes},
		{builder.CPU, "AMD Ryzen 5 7500F", "AM5", "", &no},
		{builder.CPU, "AMD Ryzen 5 8600G", "AM5", "", &yes},
		{builder.CPU, "AMD Ryzen Threadripper 3970X", "", "", nil},
	}
	for _, c := range cases {
		got := FromTitle(c.category, c.title)
		if got.Socket != c.socket || got.Memory != c.memory || (got.IntegratedGraphics == nil) != (c.graphics == nil) ||
			c.graphics != nil && *got.IntegratedGraphics != *c.graphics {
			t.Errorf("%s: socket %q memory %q graphics %v", c.title, got.Socket, got.Memory, got.IntegratedGraphics)
		}
	}
}

// Production, 2026-12-18: what the shops' tables left out or had wrong.
func TestFromTitleReadsSizesAndKinds(t *testing.T) {
	for _, c := range []struct {
		category builder.Category
		title    string
		want     builder.Specs
	}{
		{builder.Memory, "رم کامپیوتر DDR4 تک کاناله 2666 مگاهرتز CL19 کروشیال ظرفیت 16 گیگابایت", builder.Specs{Memory: "DDR4", StickGB: 16, Sticks: 1}},
		{builder.Memory, "رم کامپیوتر DDR5 دوکاناله 6000 مگاهرتز CL36 گیل مدل POLARIS RGB ظرفیت 32 گیگابایت", builder.Specs{Memory: "DDR5"}},
		{builder.Storage, "هارد دیسک اینترنال وسترن دیجیتال مدل WD BLUE WD10EZEX ظرفیت 1 ترابایت", builder.Specs{DriveType: "HDD", CapacityGB: 1000}},
		{builder.Storage, "اس اس دی اینترنال پتریوت مدل VP4300 Lite M.2 PCIe Gen4 x4 Gaming SSD ظرفیت یک ترابایت", builder.Specs{DriveType: "NVME", CapacityGB: 1000}},
		{builder.Storage, "اس اس دی اینترنال SATA ای دیتا مدل SU680 ظرفیت 256 گیگابایت", builder.Specs{DriveType: "SATA", CapacityGB: 256}},
		{builder.Storage, "هارد اس اس دی اینترنال ای دیتا مدل legend 700 ظرفیت 256 گیگابایت", builder.Specs{CapacityGB: 256}},
		{builder.Motherboard, "مادربرد ایسوس مدل PRIME B760M-A WIFI D4", builder.Specs{Socket: "LGA1700", Memory: "DDR4", FormFactor: "MATX"}},
		{builder.Motherboard, "مادربرد ایسوس مدل PRIME B760-PLUS", builder.Specs{Socket: "LGA1700"}},
		{builder.Motherboard, "ASRock B760M-ITX/D4", builder.Specs{Socket: "LGA1700", Memory: "DDR4"}},
	} {
		if got := FromTitle(c.category, c.title); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v", c.title, got)
		}
	}
}

func TestCPUModel(t *testing.T) {
	for title, want := range map[string]string{
		"پردازنده اینتل مدل Core i5 12400F Tray":             "12400F",
		"پردازنده مرکزی اینتل سری Alder Lake Core i5-12400f": "12400F",
		"پردازنده ای ام دی مدل Ryzen 5 7500F":                "RYZEN 7500F",
		"Intel Core Ultra 7 265KF":                           "ULTRA 265KF",
		"پردازنده سرور":                                      "",
	} {
		if got := CPUModel(title); got != want {
			t.Errorf("%q: %q, want %q", title, got, want)
		}
	}
}
