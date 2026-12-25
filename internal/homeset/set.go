package homeset

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"shop-assist/internal/appliance"
	"shop-assist/internal/shop"
)

// Set is one of an account's home lists. An account may have MaxSets of them.
type Set struct {
	ID string `json:"id"`
	// Name is empty for a list never named.
	Name         string    `json:"name"`
	BudgetTomans *int64    `json:"budgetTomans"`
	Items        []SetItem `json:"items"`
	// Revision counts the saves; 0 is a set never saved.
	Revision  int64     `json:"revision"`
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

// SetItem is a chosen appliance, or the owner's own item when Kind is empty.
// The price is the owner's note of what it cost when last read.
type SetItem struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind,omitempty"`
	Name        string     `json:"name"`
	Ref         string     `json:"ref,omitempty"`
	URL         string     `json:"url,omitempty"`
	Image       string     `json:"image,omitempty"`
	Size        float64    `json:"size,omitempty"`
	PriceTomans *int64     `json:"priceTomans"`
	SoldOut     bool       `json:"soldOut,omitempty"`
	CheckedAt   *time.Time `json:"checkedAt,omitempty"`
	Quantity    int        `json:"quantity"`
	Bought      bool       `json:"bought"`
	Why         string     `json:"why,omitempty"`
}

const (
	// MaxSets is how many lists an account may keep.
	MaxSets     = 20
	maxSetName  = 60
	maxOwnItems = 40
	maxQuantity = 9
)

// ErrInvalidSet means a set breaks a rule of Validate.
var ErrInvalidSet = errors.New("invalid home set")

// ErrChanged means the set was saved from elsewhere since the caller read it.
var ErrChanged = errors.New("home set changed")

// ErrTooMany means the account has MaxSets lists already.
var ErrTooMany = errors.New("too many home sets")

var setID = regexp.MustCompile(`^[0-9a-f]{24}$`)

// ValidID reports whether id is one a browser makes for a list.
func ValidID(id string) bool { return setID.MatchString(id) }

func validPrice(p *int64) bool { return p == nil || *p >= 0 && *p <= MaxBudgetTomans }

func validLink(link string) bool {
	if link == "" {
		return true
	}
	u, err := url.Parse(link)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && len(link) <= 1000
}

// Validate checks a set before it is stored: at most one item per kind.
func (s Set) Validate() error {
	if !ValidID(s.ID) || utf8.RuneCountInString(s.Name) > maxSetName || s.Name != strings.TrimSpace(s.Name) ||
		!validPrice(s.BudgetTomans) || s.Revision < 0 {
		return ErrInvalidSet
	}
	ids, kinds, own := map[string]bool{}, map[string]bool{}, 0
	for _, it := range s.Items {
		if it.ID == "" || len(it.ID) > 64 || ids[it.ID] || strings.TrimSpace(it.Name) == "" || utf8.RuneCountInString(it.Name) > 400 ||
			!validPrice(it.PriceTomans) || it.Quantity < 1 || it.Quantity > maxQuantity || it.Size < 0 ||
			!validLink(it.URL) || !validLink(it.Image) || utf8.RuneCountInString(it.Why) > maxWhyRunes {
			return ErrInvalidSet
		}
		ids[it.ID] = true
		if it.Kind == "" {
			if own++; own > maxOwnItems || it.Ref != "" || it.URL != "" {
				return ErrInvalidSet
			}
			continue
		}
		_, known := appliance.Find(it.Kind)
		if _, err := shop.ParseRef(it.Ref); err != nil || !known || kinds[it.Kind] {
			return ErrInvalidSet
		}
		kinds[it.Kind] = true
	}
	return nil
}
