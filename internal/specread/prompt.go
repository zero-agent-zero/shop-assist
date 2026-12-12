// Package specread reads and caches Digikala product specs, using a
// language model to fill gaps in the table parser.
package specread

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/llm"
	"shop-assist/internal/shop"
	"shop-assist/internal/specparse"
)

const maxUserRunes = 6000

var categoryNames = map[builder.Category]string{
	builder.Case:        "PC case",
	builder.Motherboard: "motherboard",
	builder.CPU:         "CPU",
	builder.Cooler:      "CPU cooler",
	builder.Memory:      "memory (RAM) module",
	builder.Storage:     "storage drive",
	builder.Graphics:    "graphics card",
	builder.Power:       "power supply",
}

const formFactorValues = "one of EATX, ATX, MATX, ITX"

// FieldGuide describes one spec field for the model; powerWatts differs by category.
func FieldGuide(category builder.Category, field string) string {
	switch field {
	case "socket":
		return `"socket": the CPU socket as a string, e.g. "AM5", "AM4", "LGA1700", "LGA1851"`
	case "sockets":
		return `"sockets": a list of every supported CPU socket, e.g. ["AM5", "AM4", "LGA1700"]`
	case "memory":
		return `"memory": the memory type as a string, "DDR4" or "DDR5"`
	case "formFactor":
		return `"formFactor": the board size as a string, ` + formFactorValues
	case "formFactors":
		return `"formFactors": a list of every supported motherboard size, each ` + formFactorValues
	case "powerWatts":
		if category == builder.Graphics {
			return `"powerWatts": total board power (TBP / TGP) in watts as an integer, e.g. 200`
		}
		return `"powerWatts": peak package power in watts as an integer (AMD PPT, Intel Max Turbo Power), not TDP, e.g. 88 for a Ryzen 5 7600`
	case "wattage":
		return `"wattage": the rated output in watts as an integer, e.g. 650`
	case "stickGB":
		return `"stickGB": the size of ONE memory stick in GB as an integer, e.g. 8 for a 16 GB (2 x 8 GB) kit`
	case "sticks":
		return `"sticks": how many sticks are in the box as an integer, e.g. 2 for a dual-channel kit, 1 for a single stick`
	case "memorySlots":
		return `"memorySlots": the number of RAM (DIMM) slots as an integer, e.g. 4`
	case "m2Slots":
		return `"m2Slots": the number of M.2 slots for SSDs as an integer, e.g. 2`
	case "driveType":
		return `"driveType": "NVME" for an M.2 NVMe SSD, "SATA" for a SATA SSD (2.5 inch or M.2 SATA), "HDD" for a hard disk`
	case "capacityGB":
		return `"capacityGB": the capacity in GB as an integer, with 1 TB = 1000, e.g. 512 or 2000`
	case "integratedGraphics":
		return `"integratedGraphics": true when the CPU has built-in graphics (a display output without a graphics card), false when it has none (e.g. Ryzen "F" or Intel "F" models)`
	}
	return ""
}

// Prompt asks for the specified fields. A nil list asks for every needed field.
func Prompt(category builder.Category, specs shop.ProductSpecs, fields []string) []llm.Message {
	return PromptWithMaker(category, specs, fields, false)
}

// PromptWithMaker is Prompt that, when maker is true, also asks for the maker's
// model name, which matches the listing to the same part in other shops.
func PromptWithMaker(category builder.Category, specs shop.ProductSpecs, fields []string, maker bool) []llm.Message {
	name := categoryNames[category]
	var sys strings.Builder
	sys.WriteString("You read PC part specifications from a shop's product page.\n")
	fmt.Fprintf(&sys, "Category: %s\n", category)
	sys.WriteString("Reply with one JSON object only, no prose, with these keys:\n")
	fmt.Fprintf(&sys, `- "matchesCategory": true, or false when the product is not a %s`+"\n", name)
	if fields == nil {
		fields = specparse.Needed(category)
	}
	for _, field := range fields {
		fmt.Fprintf(&sys, "- %s\n", FieldGuide(category, field))
	}
	if maker {
		sys.WriteString(`- "makerModel": the maker's own model name in Latin letters, with brand and model number but without the product type or colour, e.g. "MSI GeForce RTX 4060 Ti Gaming X Slim 16G"` + "\n")
	}
	sys.WriteString("Use null for anything the page does not state. Never guess.")

	return []llm.Message{
		{Role: "system", Content: sys.String()},
		{Role: "user", Content: userMessage(specs)},
	}
}

func userMessage(specs shop.ProductSpecs) string {
	var b strings.Builder
	b.WriteString(truncateRunes("Product: "+specs.Title, maxUserRunes))
	used := utf8.RuneCountInString(b.String())
	for _, row := range specs.Rows {
		line := "\n" + row.Title + ": " + row.Value
		n := utf8.RuneCountInString(line)
		if used+n > maxUserRunes {
			break
		}
		b.WriteString(line)
		used += n
	}
	return b.String()
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
