package builder

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type Category string

const (
	Case           Category = "case"
	Motherboard    Category = "motherboard"
	CPU            Category = "cpu"
	Cooler         Category = "cooler"
	Memory         Category = "memory"
	Storage        Category = "storage"
	Graphics       Category = "graphics"
	Power          Category = "power"
	MaxPriceTomans          = 1_000_000_000_000
)

// Categories lists every supported category in physical assembly order: the
// order a builder would install parts into an empty case.
var Categories = []Category{Case, Motherboard, CPU, Cooler, Memory, Storage, Graphics, Power}

func ValidCategory(category Category) bool { return slices.Contains(Categories, category) }

// Specs holds the normalized fields that compatibility rules read. Each field
// belongs to specific categories; see specFields.
type Specs struct {
	Socket      string   `json:"socket,omitempty"`      // cpu, motherboard
	Memory      string   `json:"memory,omitempty"`      // motherboard, memory
	FormFactor  string   `json:"formFactor,omitempty"`  // motherboard
	FormFactors []string `json:"formFactors,omitempty"` // case: supported motherboard sizes
	Sockets     []string `json:"sockets,omitempty"`     // cooler: supported CPU sockets
	PowerWatts  int      `json:"powerWatts,omitempty"`  // cpu (peak package power), graphics (board power)
	Wattage     int      `json:"wattage,omitempty"`     // power supply rated output
	StickGB     int      `json:"stickGB,omitempty"`     // memory: size of one stick
	Sticks      int      `json:"sticks,omitempty"`      // memory: sticks in one pack (a 2x8 kit is 2)
	MemorySlots int      `json:"memorySlots,omitempty"` // motherboard: RAM slots
	M2Slots     int      `json:"m2Slots,omitempty"`     // motherboard: M.2 slots for NVMe drives
	DriveType   string   `json:"driveType,omitempty"`   // storage: NVME, SATA (SSD) or HDD
	CapacityGB  int      `json:"capacityGB,omitempty"`  // storage: capacity in GB (1 TB = 1000)
	// IntegratedGraphics says whether a CPU has built-in graphics; cpu only and
	// not a form field.
	IntegratedGraphics *bool `json:"integratedGraphics,omitempty"`
}

type Selection struct {
	Category       Category          `json:"category"`
	CatalogName    string            `json:"catalogName,omitempty"`
	CatalogID      string            `json:"catalogId,omitempty"`
	CustomName     string            `json:"customName,omitempty"`
	Specs          Specs             `json:"specs"`
	PriceTomans    *int64            `json:"priceTomans"`
	PriceUpdatedAt *time.Time        `json:"priceUpdatedAt,omitempty"`
	PriceSource    string            `json:"priceSource,omitempty"` // "" == manual
	Digikala       *DigikalaQuote    `json:"digikala,omitempty"`
	DigikalaToken  string            `json:"digikalaToken,omitempty"`
	FieldSources   map[string]string `json:"fieldSources,omitempty"`
	SourceURL      string            `json:"sourceUrl,omitempty"`
	AIFields       []string          `json:"aiFields,omitempty"` // spec fields read by AI from a Digikala listing
	// Quantity is how many units of the part the build holds; 0 means 1.
	// Only memory may hold more than one (up to MaxMemoryCount).
	Quantity int `json:"quantity,omitempty"`
}

const (
	// MaxDrives is how many storage selections a build may hold.
	MaxDrives = 4
	// MaxMemoryCount is the most memory units one memory selection may count.
	MaxMemoryCount = 4
)

// Units is the selection's quantity, at least 1.
func (s Selection) Units() int64 {
	if s.Quantity <= 0 {
		return 1
	}
	return int64(s.Quantity)
}

// LineTomans is the unit price times Units, or nil when unpriced.
func (s Selection) LineTomans() *int64 {
	if s.PriceTomans == nil {
		return nil
	}
	line := *s.PriceTomans * s.Units()
	return &line
}

var knownSockets = []string{
	"AM2", "AM2+", "AM3", "AM3+", "AM4", "AM5", "FM1", "FM2", "FM2+",
	"TR4", "STRX4", "SWRX8", "STR5", "SP3", "SP5", "SP6",
	"LGA775", "LGA1150", "LGA1151", "LGA1155", "LGA1156", "LGA1200",
	"LGA1366", "LGA1700", "LGA1851", "LGA2011", "LGA2011-3", "LGA2066",
	"LGA3647", "LGA4189", "LGA4677",
}

var knownFormFactors = []string{"EATX", "ATX", "MATX", "ITX"}

// Drive types: NVME is an M.2 NVMe SSD, SATA a SATA SSD, HDD a hard disk.
var knownDriveTypes = []string{"NVME", "SATA", "HDD"}

// Upper bounds for the memory and storage counts; zero means unknown.
const (
	maxStickGB     = 256
	maxSticks      = 8
	maxMemorySlots = 16
	maxM2Slots     = 12
	minCapacityGB  = 16
	maxCapacityGB  = 100_000
)

func knownDriveType(value string) bool { return slices.Contains(knownDriveTypes, value) }

func inRange(n, max int) bool { return n >= 0 && n <= max }

func validCapacity(gb int) bool { return gb >= minCapacityGB && gb <= maxCapacityGB }

func knownSocket(socket string) bool    { return slices.Contains(knownSockets, socket) }
func knownFormFactor(value string) bool { return slices.Contains(knownFormFactors, value) }
func knownMemory(memory string) bool {
	switch memory {
	case "DDR1", "DDR2", "DDR3", "DDR4", "DDR5":
		return true
	}
	return false
}

var formFactorAliases = map[string]string{
	"E-ATX": "EATX", "EXTENDEDATX": "EATX",
	"MICROATX": "MATX", "MICRO-ATX": "MATX", "M-ATX": "MATX", "UATX": "MATX", "µATX": "MATX",
	"MINIITX": "ITX", "MINI-ITX": "ITX", "MITX": "ITX",
}

func cleanToken(value string) string {
	return strings.ToUpper(strings.Join(strings.Fields(value), ""))
}

func cleanFormFactor(value string) string {
	value = cleanToken(value)
	if alias, ok := formFactorAliases[value]; ok {
		return alias
	}
	return value
}

func cleanList(values []string, clean func(string) string) []string {
	if len(values) == 0 {
		return nil
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = clean(value); value != "" && !slices.Contains(result, value) {
			result = append(result, value)
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

func NormalizeSpecs(specs Specs) Specs {
	return Specs{
		Socket:      cleanToken(specs.Socket),
		Memory:      cleanToken(specs.Memory),
		FormFactor:  cleanFormFactor(specs.FormFactor),
		FormFactors: cleanList(specs.FormFactors, cleanFormFactor),
		Sockets:     cleanList(specs.Sockets, cleanToken),
		PowerWatts:  specs.PowerWatts,
		Wattage:     specs.Wattage,
		StickGB:     specs.StickGB,
		Sticks:      specs.Sticks,
		MemorySlots: specs.MemorySlots,
		M2Slots:     specs.M2Slots,
		DriveType:   cleanToken(specs.DriveType),
		CapacityGB:  specs.CapacityGB,

		IntegratedGraphics: specs.IntegratedGraphics,
	}
}

// ValidateSpecs requires known specification values for curated catalog records.
func ValidateSpecs(category Category, specs Specs) error {
	specs = NormalizeSpecs(specs)
	if err := validateSpecFields(category, specs); err != nil {
		return err
	}
	if specs.Socket != "" && !knownSocket(specs.Socket) {
		return fmt.Errorf("unknown catalog socket %q", specs.Socket)
	}
	for _, socket := range specs.Sockets {
		if !knownSocket(socket) {
			return fmt.Errorf("unknown catalog cooler socket %q", socket)
		}
	}
	if specs.Memory != "" && !knownMemory(specs.Memory) {
		return fmt.Errorf("unknown catalog memory generation %q", specs.Memory)
	}
	for _, value := range append([]string{specs.FormFactor}, specs.FormFactors...) {
		if value != "" && !knownFormFactor(value) {
			return fmt.Errorf("unknown catalog form factor %q", value)
		}
	}
	return nil
}

func validateSpecFields(category Category, specs Specs) error {
	if !ValidCategory(category) {
		return fmt.Errorf("unknown category %q", category)
	}
	allowed := func(field string, present bool, categories ...Category) error {
		if present && !slices.Contains(categories, category) {
			return fmt.Errorf("unexpected %s field for %s", field, category)
		}
		return nil
	}
	for _, err := range []error{
		allowed("socket", specs.Socket != "", CPU, Motherboard),
		allowed("memory", specs.Memory != "", Memory, Motherboard),
		allowed("formFactor", specs.FormFactor != "", Motherboard),
		allowed("formFactors", len(specs.FormFactors) > 0, Case),
		allowed("sockets", len(specs.Sockets) > 0, Cooler),
		allowed("powerWatts", specs.PowerWatts != 0, CPU, Graphics),
		allowed("wattage", specs.Wattage != 0, Power),
		allowed("integratedGraphics", specs.IntegratedGraphics != nil, CPU),
		allowed("stickGB", specs.StickGB != 0, Memory),
		allowed("sticks", specs.Sticks != 0, Memory),
		allowed("memorySlots", specs.MemorySlots != 0, Motherboard),
		allowed("m2Slots", specs.M2Slots != 0, Motherboard),
		allowed("driveType", specs.DriveType != "", Storage),
		allowed("capacityGB", specs.CapacityGB != 0, Storage),
	} {
		if err != nil {
			return err
		}
	}
	if specs.PowerWatts < 0 || specs.PowerWatts > 2000 || specs.Wattage < 0 || specs.Wattage > 5000 {
		return fmt.Errorf("invalid power specification for %s", category)
	}
	if !inRange(specs.StickGB, maxStickGB) || !inRange(specs.Sticks, maxSticks) || !inRange(specs.MemorySlots, maxMemorySlots) ||
		!inRange(specs.M2Slots, maxM2Slots) || (specs.CapacityGB != 0 && !validCapacity(specs.CapacityGB)) ||
		(specs.DriveType != "" && !knownDriveType(specs.DriveType)) {
		return fmt.Errorf("invalid memory or storage specification for %s", category)
	}
	if len(specs.FormFactors) > 8 || len(specs.Sockets) > 24 {
		return fmt.Errorf("too many specification values for %s", category)
	}
	texts := append([]string{specs.Socket, specs.Memory, specs.FormFactor}, specs.FormFactors...)
	for _, value := range append(texts, specs.Sockets...) {
		if utf8.RuneCountInString(value) > 40 || strings.ContainsFunc(value, unicode.IsControl) {
			return fmt.Errorf("invalid specification for %s", category)
		}
	}
	return nil
}

func ValidateSelections(selections []Selection) error {
	seen := make(map[Category]int)
	for _, selection := range selections {
		seen[selection.Category]++
		limit := 1
		if selection.Category == Storage {
			limit = MaxDrives
		}
		if seen[selection.Category] > limit {
			return fmt.Errorf("too many %s selections", selection.Category)
		}
		maxQuantity := 1
		if selection.Category == Memory {
			maxQuantity = MaxMemoryCount
		}
		if selection.Quantity < 0 || selection.Quantity > maxQuantity {
			return fmt.Errorf("quantity for %s must be between 1 and %d", selection.Category, maxQuantity)
		}
		if err := validateSpecFields(selection.Category, selection.Specs); err != nil {
			return err
		}
		if len(selection.AIFields) > len(specFieldNames) {
			return fmt.Errorf("too many AI fields for %s", selection.Category)
		}
		for _, field := range selection.AIFields {
			if !slices.Contains(specFieldNames, field) {
				return fmt.Errorf("unknown AI field %q", field)
			}
		}
		name := strings.TrimSpace(selection.CustomName)
		if (selection.CatalogID == "") == (name == "") || utf8.RuneCountInString(name) > 160 {
			return fmt.Errorf("provide one catalog ID or a custom name of at most 160 characters")
		}
		switch selection.PriceSource {
		case "", PriceManual:
		case PriceDigikala:
			if selection.Digikala == nil {
				return fmt.Errorf("a Digikala price needs a product snapshot")
			}
		default:
			return fmt.Errorf("unknown price source %q", selection.PriceSource)
		}
		if selection.PriceTomans != nil && (*selection.PriceTomans < 0 || *selection.PriceTomans > MaxPriceTomans) {
			return fmt.Errorf("price must be between zero and %d tomans", MaxPriceTomans)
		}
	}
	return nil
}

func TotalTomans(selections []Selection) (total int64, missing int) {
	for _, selection := range selections {
		if line := selection.LineTomans(); line == nil {
			missing++
		} else {
			total += *line
		}
	}
	return total, missing
}
