package specread

import (
	"cmp"
	"encoding/json"
	"math"
	"strings"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/specparse"
)

// Parse reads the model's reply. It takes the first JSON object in the reply,
// ignoring surrounding prose or code fences, and keeps only the category's
// fields with values builder.KnownSpecs accepts. A missing matchesCategory
// counts as true; it may also be the string "true" or "false" in any case.
// Watts below sane floors are dropped. ErrUnavailable means the reply holds
// no JSON object.
func Parse(category builder.Category, reply string) (Result, error) {
	obj, ok := FirstObject(reply)
	if !ok {
		return Result{}, ErrUnavailable
	}
	matches := true
	if raw, ok := obj["matchesCategory"]; ok {
		var b bool
		var str string
		switch {
		case json.Unmarshal(raw, &b) == nil:
			matches = b
		case json.Unmarshal(raw, &str) == nil && strings.EqualFold(strings.TrimSpace(str), "false"):
			matches = false
		}
	}
	if !matches {
		return Result{MatchesCategory: false}, nil
	}
	fields := builder.CategoryFields(category)
	var specs builder.Specs
	for _, field := range fields {
		raw, ok := obj[field]
		if !ok {
			continue
		}
		switch field {
		case "socket":
			specs.Socket = readString(raw)
		case "memory":
			specs.Memory = readString(raw)
		case "formFactor":
			specs.FormFactor = readString(raw)
		case "formFactors":
			specs.FormFactors = readList(raw)
		case "sockets":
			specs.Sockets = readList(raw)
		case "powerWatts":
			specs.PowerWatts = atLeast(readWatts(raw), minPowerWatts)
		case "wattage":
			specs.Wattage = atLeast(readWatts(raw), minWattage)
		case "stickGB":
			specs.StickGB = readWatts(raw)
		case "sticks":
			specs.Sticks = readWatts(raw)
		case "memorySlots":
			specs.MemorySlots = readWatts(raw)
		case "m2Slots":
			specs.M2Slots = readWatts(raw)
		case "driveType":
			specs.DriveType = readString(raw)
		case "capacityGB":
			specs.CapacityGB = readWatts(raw)
		}
	}
	if category == builder.CPU {
		specs.IntegratedGraphics = readBool(obj["integratedGraphics"])
	}
	specs = builder.KnownSpecs(category, specs)
	maker := strings.TrimSpace(readString(obj["makerModel"]))
	if utf8.RuneCountInString(maker) > 120 {
		maker = ""
	}
	return Result{Specs: specs, AIFields: builder.PresentFields(specs), MatchesCategory: true, MakerModel: maker}, nil
}

// Floors for AI-read watts: smaller values are misreads (a thousands
// separator taken as a decimal point, a unit mix-up) and are dropped.
const (
	minWattage    = 100 // power supply
	minPowerWatts = 5   // CPU or graphics card draw
)

func atLeast(n, floor int) int {
	if n < floor {
		return 0
	}
	return n
}

// FirstObject decodes one JSON value from each '{' in turn and returns the
// first that is an object; trailing text after it is ignored.
func FirstObject(reply string) (map[string]json.RawMessage, bool) {
	for i := strings.IndexByte(reply, '{'); i >= 0; {
		var obj map[string]json.RawMessage
		dec := json.NewDecoder(strings.NewReader(reply[i:]))
		if dec.Decode(&obj) == nil && obj != nil {
			return obj, true
		}
		next := strings.IndexByte(reply[i+1:], '{')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return nil, false
}

// readString accepts a string, or the first string of a list.
func readString(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	if list := readList(raw); len(list) > 0 {
		return list[0]
	}
	return ""
}

// readList accepts a list of strings or a single string.
func readList(raw json.RawMessage) []string {
	var items []any
	if json.Unmarshal(raw, &items) == nil {
		var out []string
		for _, item := range items {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	var s string
	if json.Unmarshal(raw, &s) == nil && s != "" {
		return []string{s}
	}
	return nil
}

// readWatts (used for every whole-number field) accepts a JSON number, or a string whose first digit run (after
// mapping Persian and Arabic digits to Latin and dropping thousands
// separators) is the value.
func readWatts(raw json.RawMessage) int {
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		if f < 0 || f > math.MaxInt32 {
			return 0
		}
		return int(math.Round(f))
	}
	var s string
	if json.Unmarshal(raw, &s) != nil {
		return 0
	}
	n, _ := specparse.FirstInteger(s)
	return n
}

// readBool reads true or false, also as a string in any case; else nil.
func readBool(raw json.RawMessage) *bool {
	var b bool
	var str string
	switch {
	case raw == nil || strings.TrimSpace(string(raw)) == "null":
		return nil
	case json.Unmarshal(raw, &b) == nil:
		return &b
	case json.Unmarshal(raw, &str) == nil:
		switch strings.ToLower(strings.TrimSpace(str)) {
		case "true":
			b = true
			return &b
		case "false":
			return &b
		}
	}
	return nil
}

// fillGaps keeps every field read from the table, including an explicit
// false for integrated graphics.
func fillGaps(table, ai builder.Specs) builder.Specs {
	if len(table.FormFactors) == 0 {
		table.FormFactors = ai.FormFactors
	}
	if len(table.Sockets) == 0 {
		table.Sockets = ai.Sockets
	}
	table.Socket = cmp.Or(table.Socket, ai.Socket)
	table.Memory = cmp.Or(table.Memory, ai.Memory)
	table.FormFactor = cmp.Or(table.FormFactor, ai.FormFactor)
	table.PowerWatts = cmp.Or(table.PowerWatts, ai.PowerWatts)
	table.Wattage = cmp.Or(table.Wattage, ai.Wattage)
	table.StickGB = cmp.Or(table.StickGB, ai.StickGB)
	table.Sticks = cmp.Or(table.Sticks, ai.Sticks)
	table.MemorySlots = cmp.Or(table.MemorySlots, ai.MemorySlots)
	table.M2Slots = cmp.Or(table.M2Slots, ai.M2Slots)
	table.DriveType = cmp.Or(table.DriveType, ai.DriveType)
	table.CapacityGB = cmp.Or(table.CapacityGB, ai.CapacityGB)
	table.IntegratedGraphics = cmp.Or(table.IntegratedGraphics, ai.IntegratedGraphics)
	return table
}
