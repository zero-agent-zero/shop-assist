// Package specverify checks a Digikala part's specs against manufacturer and
// Wikipedia pages with a language model, and lets Go alone decide whether the
// part is trusted enough to enter the catalog.
package specverify

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"shop-assist/internal/builder"
	"shop-assist/internal/catalog"
)

// Candidate is a Digikala part to verify.
type Candidate struct {
	ProductID int64
	Category  builder.Category
	Title     string        // Digikala title
	Specs     builder.Specs // AI-read from Digikala
}

// Report is the model's final JSON.
type Report struct {
	Identity     string                 `json:"identity"` // "confirmed" | "different" | "not_found"
	Manufacturer string                 `json:"manufacturer"`
	Model        string                 `json:"model"`
	SourceURL    string                 `json:"sourceUrl"`
	Fields       map[string]FieldReport `json:"fields"`
}

// FieldReport is the model's finding for one field.
type FieldReport struct {
	Status string          `json:"status"` // "confirmed" | "different" | "not_found"
	Value  json.RawMessage `json:"value,omitempty"`
}

const (
	statusConfirmed = "confirmed"
	statusDifferent = "different"
	maxNameRunes    = 80
)

const fieldIntegratedGraphics = "integratedGraphics"

// RequiredFields lists the fields a part needs verified: the category's spec
// fields, plus integratedGraphics for a CPU.
func RequiredFields(category builder.Category) []string {
	fields := builder.CategoryFields(category)
	if category == builder.CPU {
		fields = append(fields, fieldIntegratedGraphics)
	}
	return fields
}

// Decide turns a report into a catalog part, or refuses. It is strict: the
// identity must be confirmed by a page the model was actually shown, and
// every required field must be confirmed (matching the candidate) or
// corrected with a value our own normalization accepts.
func Decide(c Candidate, r Report, fetched map[string]bool) (catalog.Part, bool) {
	if !builder.ValidCategory(c.Category) || c.ProductID <= 0 || r.Identity != statusConfirmed {
		return catalog.Part{}, false
	}
	manufacturer, model := strings.TrimSpace(r.Manufacturer), strings.TrimSpace(r.Model)
	if !goodName(manufacturer) || !goodName(model) {
		return catalog.Part{}, false
	}
	if r.SourceURL == "" || !fetched[r.SourceURL] {
		return catalog.Part{}, false
	}
	known := builder.KnownSpecs(c.Category, c.Specs)
	var specs builder.Specs
	for _, field := range RequiredFields(c.Category) {
		fr, ok := r.Fields[field]
		if !ok {
			return catalog.Part{}, false
		}
		var from builder.Specs
		switch fr.Status {
		case statusConfirmed:
			from = known
		case statusDifferent:
			var ok bool
			if from, ok = decodeField(c.Category, field, fr.Value); !ok {
				return catalog.Part{}, false
			}
		default:
			return catalog.Part{}, false
		}
		if !copyField(&specs, from, field) {
			return catalog.Part{}, false
		}
	}
	specs = builder.KnownSpecs(c.Category, specs)
	if err := builder.ValidateSpecs(c.Category, specs); err != nil {
		return catalog.Part{}, false
	}
	return catalog.Part{
		ID:                fmt.Sprintf("dk-%d", c.ProductID),
		Category:          c.Category,
		Manufacturer:      manufacturer,
		Model:             model,
		SourceURL:         r.SourceURL,
		Specs:             specs,
		Origin:            catalog.OriginLearned,
		DigikalaProductID: c.ProductID,
	}, true
}

func goodName(s string) bool {
	n := utf8.RuneCountInString(s)
	return n >= 1 && n <= maxNameRunes && !strings.ContainsFunc(s, unicode.IsControl)
}

// decodeField reads a corrected value for one field into a Specs holding just
// that field, by the field's type. A value of the wrong type is refused.
func decodeField(category builder.Category, field string, raw json.RawMessage) (builder.Specs, bool) {
	var s builder.Specs
	if len(raw) == 0 {
		return s, false
	}
	switch field {
	case "socket", "memory", "formFactor":
		var v string
		if json.Unmarshal(raw, &v) != nil {
			return s, false
		}
		switch field {
		case "socket":
			s.Socket = v
		case "memory":
			s.Memory = v
		default:
			s.FormFactor = v
		}
	case "formFactors", "sockets":
		var v []string
		if json.Unmarshal(raw, &v) != nil || len(v) == 0 {
			return s, false
		}
		if field == "sockets" {
			s.Sockets = v
		} else {
			s.FormFactors = v
		}
	case "powerWatts", "wattage":
		var f float64
		if json.Unmarshal(raw, &f) != nil || f != math.Trunc(f) || f < 1 || f > 5000 {
			return s, false
		}
		if field == "wattage" {
			s.Wattage = int(f)
		} else {
			s.PowerWatts = int(f)
		}
	case fieldIntegratedGraphics:
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return s, false
		}
		s.IntegratedGraphics = &b
	default:
		return s, false
	}
	known := builder.KnownSpecs(category, s)
	// a list that lost entries to normalization is not what the page said
	if len(known.FormFactors) != len(s.FormFactors) || len(known.Sockets) != len(s.Sockets) {
		return s, false
	}
	return known, true
}

// copyField copies one field from src into dst and reports whether src had a
// non-empty value for it.
func copyField(dst *builder.Specs, src builder.Specs, field string) bool {
	switch field {
	case "socket":
		dst.Socket = src.Socket
		return src.Socket != ""
	case "memory":
		dst.Memory = src.Memory
		return src.Memory != ""
	case "formFactor":
		dst.FormFactor = src.FormFactor
		return src.FormFactor != ""
	case "formFactors":
		dst.FormFactors = src.FormFactors
		return len(src.FormFactors) > 0
	case "sockets":
		dst.Sockets = src.Sockets
		return len(src.Sockets) > 0
	case "powerWatts":
		dst.PowerWatts = src.PowerWatts
		return src.PowerWatts != 0
	case "wattage":
		dst.Wattage = src.Wattage
		return src.Wattage != 0
	case fieldIntegratedGraphics:
		dst.IntegratedGraphics = src.IntegratedGraphics
		return src.IntegratedGraphics != nil
	}
	return false
}
