package specparse

import (
	"html"
	"strings"

	"shop-assist/internal/builder"
)

var labels = map[builder.Category]map[string][]string{
	builder.CPU: {
		"socket":             {"سوکت", "socket", "cpu socket", "processor socket"},
		"powerWatts":         {"حداکثر توان مصرفی", "max turbo power", "maximum turbo power", "package power tracking", "peak package power", "ppt"},
		"integratedGraphics": {"پردازنده گرافیکی مجتمع", "پردازنده گرافیکی", "integrated graphics", "processor graphics"},
	},
	builder.Motherboard: {
		"socket":      {"سوکت پردازنده", "cpu socket", "processor socket", "socket"},
		"memory":      {"نوع حافظه قابل پشتیبانی", "نوع حافظه", "memory type", "supported memory type"},
		"formFactor":  {"فرم فاکتور", "form factor"},
		"memorySlots": {"تعداد اسلات حافظه", "memory slots", "dimm slots"},
		"m2Slots":     {"تعداد اسلات m.2", "m.2 slots"},
	},
	builder.Memory: {
		"memory":  {"نوع حافظه", "memory type"},
		"sticks":  {"تعداد ماژول", "number of modules", "module count"},
		"stickGB": {"ظرفیت هر ماژول", "capacity per module", "per-module capacity", "capacity per stick"},
	},
	builder.Case: {
		"formFactors": {"سازگاری با مادربرد", "motherboard compatibility", "supported motherboard form factors", "motherboard support"},
	},
	builder.Cooler: {
		"sockets": {"سازگار با سوکت های", "سوکت های پشتیبانی", "supported sockets", "socket compatibility"},
	},
	builder.Power: {
		"wattage": {"توان خروجی", "rated output", "output power", "rated wattage", "wattage"},
	},
	builder.Storage: {
		"capacityGB": {"ظرفیت", "capacity", "storage capacity"},
		"driveType":  {"نوع رابط", "نوع رابط ssd", "interface", "ssd interface", "drive type"},
	},
	builder.Graphics: {
		"powerWatts": {"توان مصرفی کارت گرافیک", "total board power", "total graphics power", "tbp", "tgp"},
	},
}

var labelReplacer = strings.NewReplacer("‌", " ", "ي", "ی", "ك", "ک")

func normalizeLabel(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(labelReplacer.Replace(html.UnescapeString(s)))), " ")
}

func labelMatches(title, label string) bool {
	switch label {
	case "سوکت", "socket", "ظرفیت", "capacity", "نوع رابط", "interface":
		// Generic labels also appear on rows for different specifications.
		return title == label
	}
	return title == label || strings.Contains(" "+title+" ", " "+label+" ")
}
