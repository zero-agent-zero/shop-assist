package builder

import (
	"slices"
	"strings"
)

// specFieldNames are the Specs JSON keys in canonical order.
var specFieldNames = []string{"socket", "memory", "formFactor", "formFactors", "sockets", "powerWatts", "wattage"}

var categoryFields = map[Category][]string{
	CPU:         {"socket", "powerWatts"},
	Motherboard: {"socket", "memory", "formFactor"},
	Memory:      {"memory"},
	Case:        {"formFactors"},
	Cooler:      {"sockets"},
	Graphics:    {"powerWatts"},
	Power:       {"wattage"},
}

// CategoryFields lists the spec fields the custom-part form offers for a
// category, in canonical order. Storage has none.
func CategoryFields(category Category) []string {
	return slices.Clone(categoryFields[category])
}

// PresentFields lists the non-empty fields of specs in canonical order.
func PresentFields(specs Specs) []string {
	present := map[string]bool{
		"socket":      specs.Socket != "",
		"memory":      specs.Memory != "",
		"formFactor":  specs.FormFactor != "",
		"formFactors": len(specs.FormFactors) > 0,
		"sockets":     len(specs.Sockets) > 0,
		"powerWatts":  specs.PowerWatts != 0,
		"wattage":     specs.Wattage != 0,
	}
	var fields []string
	for _, name := range specFieldNames {
		if present[name] {
			fields = append(fields, name)
		}
	}
	return fields
}

func cleanSocket(value string) string {
	value = cleanToken(value)
	if rest := strings.TrimPrefix(value, "SOCKET"); rest != "" {
		return rest
	}
	return value
}

func keepKnown(values []string, known func(string) bool) []string {
	var kept []string
	for _, value := range values {
		if known(value) {
			kept = append(kept, value)
		}
	}
	return kept
}

// KnownSpecs normalizes specs, keeps only the category's fields and drops
// unknown values, so the result is safe to store as a custom selection.
func KnownSpecs(category Category, specs Specs) Specs {
	specs = NormalizeSpecs(specs)
	specs.Socket = cleanSocket(specs.Socket)
	specs.Sockets = cleanList(specs.Sockets, cleanSocket)
	fields := categoryFields[category]
	keep := func(name string) bool { return slices.Contains(fields, name) }
	var out Specs
	if keep("socket") && knownSocket(specs.Socket) {
		out.Socket = specs.Socket
	}
	if keep("memory") && knownMemory(specs.Memory) {
		out.Memory = specs.Memory
	}
	if keep("formFactor") && knownFormFactor(specs.FormFactor) {
		out.FormFactor = specs.FormFactor
	}
	if keep("formFactors") {
		out.FormFactors = keepKnown(specs.FormFactors, knownFormFactor)
	}
	if keep("sockets") {
		out.Sockets = keepKnown(specs.Sockets, knownSocket)
	}
	if keep("powerWatts") && specs.PowerWatts >= 1 && specs.PowerWatts <= 2000 {
		out.PowerWatts = specs.PowerWatts
	}
	if keep("wattage") && specs.Wattage >= 1 && specs.Wattage <= 5000 {
		out.Wattage = specs.Wattage
	}
	if category == CPU {
		out.IntegratedGraphics = specs.IntegratedGraphics
	}
	return out
}

// KeepAIFields returns the names in fields that specs actually has, without
// duplicates, in canonical order; nil when none.
func KeepAIFields(specs Specs, fields []string) []string {
	var kept []string
	for _, name := range PresentFields(specs) {
		if slices.Contains(fields, name) {
			kept = append(kept, name)
		}
	}
	return kept
}
