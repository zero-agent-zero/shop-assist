// Package specparse reads normalized PC part specs from Digikala spec rows.
package specparse

import (
	"html"
	"regexp"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
)

// Needed returns the fields a complete table read must provide.
func Needed(category builder.Category) []string {
	fields := builder.CategoryFields(category)
	if category == builder.CPU {
		fields = append(fields, "integratedGraphics")
	}
	return fields
}

// Parse reads the first usable row for each field. It returns field names in
// builder.PresentFields order, with integratedGraphics last when present.
func Parse(category builder.Category, rows []pricing.SpecRow) (builder.Specs, []string) {
	normalized := make([]pricing.SpecRow, 0, len(rows))
	spinning := false
	for _, row := range rows {
		title, value := normalizeLabel(row.Title), normalizeLabel(row.Value)
		normalized = append(normalized, pricing.SpecRow{Title: title, Value: value})
		if category == builder.Storage && (title == "سرعت چرخش" || title == "rotational speed" || title == "spindle speed") {
			spinning = spinning || rotationSpeed.MatchString(latinDigits(value))
		}
	}
	var out builder.Specs
	for _, field := range Needed(category) {
		// Prefer a field's primary label over its aliases.
		for _, label := range labels[category][field] {
			found := false
			for i, row := range normalized {
				if !labelMatches(row.Title, label) {
					continue
				}
				next := out
				if readField(&next, field, row, rows[i].Value, spinning) {
					next = builder.NormalizeSpecs(next)
					if builder.ValidateSpecs(category, next) == nil {
						out, found = next, true
						break
					}
				}
			}
			if found {
				break
			}
		}
	}
	fields := builder.PresentFields(out)
	if out.IntegratedGraphics != nil {
		fields = append(fields, "integratedGraphics")
	}
	return out, fields
}

var (
	rotationSpeed = regexp.MustCompile(`^[1-9][0-9]*\s*(?:rpm|دور در دقیقه)?$`)
	bareWattage   = regexp.MustCompile(`^` + quantity + `$`)
)

func readField(out *builder.Specs, field string, row pricing.SpecRow, raw string, spinning bool) bool {
	value := row.Value
	switch field {
	case "socket":
		out.Socket = oneSocket(html.UnescapeString(raw))
		return out.Socket != ""
	case "sockets":
		out.Sockets = builder.KnownSpecs(builder.Cooler, builder.Specs{Sockets: sockets(html.UnescapeString(raw))}).Sockets
		return len(out.Sockets) > 0
	case "memory":
		out.Memory = memory(value)
		return out.Memory != ""
	case "formFactor":
		out.FormFactor = value
		return value != ""
	case "formFactors":
		out.FormFactors = formFactors(value)
		return len(out.FormFactors) > 0
	case "powerWatts":
		out.PowerWatts, _ = Watts(value)
		return out.PowerWatts >= 5
	case "wattage":
		out.Wattage, _ = Watts(value)
		if bareWattage.MatchString(latinDigits(value)) {
			out.Wattage = integer(value)
		}
		return out.Wattage >= 100
	case "integratedGraphics":
		out.IntegratedGraphics = integratedGraphics(value)
		return out.IntegratedGraphics != nil
	case "stickGB":
		out.StickGB = capacityGB(value)
		return out.StickGB > 0
	case "sticks":
		out.Sticks = count(value)
		return out.Sticks > 0
	case "memorySlots":
		out.MemorySlots = count(value)
		return out.MemorySlots > 0
	case "m2Slots":
		out.M2Slots = count(value)
		return out.M2Slots > 0
	case "driveType":
		out.DriveType = driveType(row.Title, value, spinning)
		return out.DriveType != ""
	case "capacityGB":
		out.CapacityGB = capacityGB(value)
		return out.CapacityGB > 0
	}
	return false
}
