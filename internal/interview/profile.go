package interview

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"shop-assist/internal/builder"
)

// Answers are the visitor's taps from the guided steps.
type Answers struct {
	Use          string   `json:"use"`    // gaming | work | office | mixed
	Detail       string   `json:"detail"` // 1080p | 1440p | 4k | photo | video | render | ai | ""
	BudgetTomans int64    `json:"budgetTomans"`
	Tier         string   `json:"tier"`
	CPUBrand     string   `json:"cpuBrand"`
	GPUBrand     string   `json:"gpuBrand"`
	Priorities   []string `json:"priorities"`
	Note         string   `json:"note"` // at most 300 runes after trimming
	// Brands chosen from live shop results (Choices); "" is any brand.
	BoardBrand  string `json:"boardBrand"`
	MemoryBrand string `json:"memoryBrand"`
	SSDBrand    string `json:"ssdBrand"`
	HDDBrand    string `json:"hddBrand"`
	GPUMaker    string `json:"gpuMaker"`
	PowerBrand  string `json:"powerBrand"`
	CaseBrand   string `json:"caseBrand"`
	CoolerBrand string `json:"coolerBrand"`
	// Brands not wanted, by brand group; see Needs.ExcludedBrands.
	ExcludedBrands map[string][]string `json:"excludedBrands"`
	// AcceptOver asks for a build although the budget cannot cover it.
	AcceptOver bool `json:"acceptOver"`
	// Storage is "ssd" (one SSD) or "ssd_hdd" (a small SSD and a larger HDD).
	Storage string `json:"storage"`
	// Sizes the visitor chose; 0 leaves the part unconstrained.
	SSDGB        int `json:"ssdGB"`
	HDDGB        int `json:"hddGB"`
	MemoryGB     int `json:"memoryGB"`
	MemorySticks int `json:"memorySticks"`
}

// Recommendation is what the steps preselect for a use: the memory size and
// layout, the SSD of an all-SSD build, and the SSD and HDD of a split one.
type Recommendation struct {
	MemoryGB     int    `json:"memoryGB"`
	MemorySticks int    `json:"memorySticks"`
	Storage      string `json:"storage"`
	SSDGB        int    `json:"ssdGB"`
	SplitSSDGB   int    `json:"splitSsdGB"`
	HDDGB        int    `json:"hddGB"`
}

func rec(memoryGB, ssdGB, splitSSDGB, hddGB int) Recommendation {
	return Recommendation{MemoryGB: memoryGB, MemorySticks: recommendedSticks(memoryGB), Storage: StorageSSD,
		SSDGB: ssdGB, SplitSSDGB: splitSSDGB, HDDGB: hddGB}
}

// ErrInvalidAnswers means the use or detail is not one the steps offer.
var ErrInvalidAnswers = errors.New("invalid answers")

const maxNoteRunes = 300

type profile struct {
	graphics bool
	shares   map[builder.Category]float64
	want     map[builder.Category]string
	rec      Recommendation
}

func shares(cpu, graphics, board, memory, storage, power, kase, cooler float64) map[builder.Category]float64 {
	return map[builder.Category]float64{
		builder.CPU: cpu, builder.Graphics: graphics, builder.Motherboard: board, builder.Memory: memory,
		builder.Storage: storage, builder.Power: power, builder.Case: kase, builder.Cooler: cooler,
	}
}

func wants(cpu, graphics, memory, storage string) map[builder.Category]string {
	return map[builder.Category]string{
		builder.CPU:         cpu,
		builder.Graphics:    graphics,
		builder.Motherboard: "motherboard that fits the CPU",
		builder.Memory:      memory,
		builder.Storage:     storage,
		builder.Power:       "reliable power supply with headroom",
		builder.Case:        "case with good airflow",
		builder.Cooler:      "CPU cooler that keeps it cool",
	}
}

// profiles holds the starting shares and wants per use, or use/detail.
// The numbers are starting values, kept in one table to tune.
var profiles = map[string]profile{
	"gaming/1080p": {true, shares(.18, .34, .11, .08, .08, .09, .07, .05),
		wants("6-core gaming CPU", "graphics card for 1080p high settings", "16 GB DDR4 or DDR5", "1 TB NVMe SSD"), rec(16, 1000, 512, 1000)},
	"gaming/1440p": {true, shares(.17, .40, .10, .07, .07, .09, .06, .04),
		wants("fast gaming CPU", "graphics card for 1440p high settings", "32 GB", "1 TB NVMe SSD"), rec(32, 1000, 512, 2000)},
	"gaming/4k": {true, shares(.17, .40, .10, .07, .07, .09, .06, .04),
		wants("fast gaming CPU", "high-end graphics card for 4K", "32 GB", "2 TB NVMe SSD"), rec(32, 2000, 1000, 2000)},
	"work/photo": {false, shares(.30, 0, .16, .18, .14, .08, .08, .06),
		wants("CPU with integrated graphics for photo editing", "", "32 GB", "fast NVMe SSD, 1 TB or more"), rec(32, 1000, 512, 2000)},
	"work/video": {true, shares(.26, .24, .12, .12, .10, .07, .05, .04),
		wants("many-core CPU for video editing", "graphics card with good video encoding", "32 GB or more", "fast NVMe SSD, 2 TB"), rec(32, 2000, 1000, 4000)},
	"work/render": {true, shares(.26, .24, .12, .12, .10, .07, .05, .04),
		wants("many-core CPU for 3D rendering", "graphics card for GPU rendering", "32 GB or more", "fast NVMe SSD, 2 TB"), rec(32, 2000, 1000, 2000)},
	"work/ai": {true, shares(.18, .40, .10, .10, .08, .07, .04, .03),
		wants("modern CPU", "graphics card with as much VRAM as possible", "32 GB or more", "fast NVMe SSD, 2 TB"), rec(32, 2000, 1000, 2000)},
	"office": {false, shares(.30, 0, .18, .15, .15, .08, .09, .05),
		wants("CPU with integrated graphics for office work", "", "16 GB", "512 GB NVMe SSD"), rec(16, 512, 256, 1000)},
	"mixed": {true, shares(.20, .30, .12, .08, .08, .09, .07, .06),
		wants("balanced 6-core CPU", "mid-range graphics card", "16 GB or more", "1 TB NVMe SSD"), rec(16, 1000, 512, 1000)},
}

var details = map[string][]string{
	"gaming": {"1080p", "1440p", "4k"},
	"work":   {"photo", "video", "render", "ai"},
	"office": nil,
	"mixed":  nil,
}

var defaultDetail = map[string]string{"gaming": "1080p", "work": "video"}

// profileFor finds the profile of a use and detail; detail falls back to
// the use's default.
func profileFor(use, detail string) (p profile, cleanUse, cleanDetail string, err error) {
	use = strings.ToLower(strings.TrimSpace(use))
	detail = strings.ToLower(strings.TrimSpace(detail))
	allowed, ok := details[use]
	if !ok {
		return profile{}, "", "", ErrInvalidAnswers
	}
	key := use
	if allowed != nil {
		if detail == "" {
			detail = defaultDetail[use]
		}
		if !slices.Contains(allowed, detail) {
			return profile{}, "", "", ErrInvalidAnswers
		}
		key = use + "/" + detail
	} else if detail != "" {
		return profile{}, "", "", ErrInvalidAnswers
	}
	return profiles[key], use, detail, nil
}

// Recommend is what the steps preselect for a use and detail.
func Recommend(use, detail string) (Recommendation, error) {
	p, _, _, err := profileFor(use, detail)
	return p.rec, err
}

// sizeText writes a size in GB as people read it: "512 GB", "2 TB".
func sizeText(gb int) string {
	if gb >= 1000 && gb%1000 == 0 {
		return fmt.Sprintf("%d TB", gb/1000)
	}
	return fmt.Sprintf("%d GB", gb)
}

// NeedsFrom turns the guided answers into a normalized shopping list.
func NeedsFrom(a Answers) (Needs, error) {
	p, use, detail, err := profileFor(a.Use, a.Detail)
	if err != nil {
		return Needs{}, err
	}
	// Office skips the CPU and graphics brands, so one chosen before the use changed is dropped.
	cpuBrand, gpuBrand := a.CPUBrand, a.GPUBrand
	if use == "office" {
		cpuBrand, gpuBrand = "", ""
	}
	n := Needs{
		BudgetTomans:  a.BudgetTomans,
		Summary:       strings.TrimSpace(use + " " + detail),
		Note:          a.Note,
		NeedsGraphics: p.graphics,
		Parts:         map[builder.Category]PartNeed{},
		Tier:          a.Tier,
		CPUBrand:      cpuBrand,
		GPUBrand:      gpuBrand,
		Priorities:    a.Priorities,
		BoardBrand:    a.BoardBrand,
		MemoryBrand:   a.MemoryBrand,
		SSDBrand:      a.SSDBrand,
		HDDBrand:      a.HDDBrand,
		GPUMaker:      a.GPUMaker,
		PowerBrand:    a.PowerBrand,
		CaseBrand:     a.CaseBrand,
		CoolerBrand:   a.CoolerBrand,
		AcceptOver:    a.AcceptOver,

		ExcludedBrands: a.ExcludedBrands,
		Storage:        strings.TrimSpace(a.Storage),
		SSDGB:          a.SSDGB,
		HDDGB:          a.HDDGB,
		MemoryGB:       a.MemoryGB,
		MemorySticks:   a.MemorySticks,
	}
	split := n.Storage == StorageSplit
	for _, c := range builder.Categories {
		if c == builder.Graphics && !p.graphics {
			continue
		}
		n.Parts[c] = PartNeed{Want: p.want[c], Query: defaultQueries[c], Share: p.shares[c]}
	}
	// The memory and drive wants name the chosen sizes, or the recommended
	// ones when the visitor left them open.
	memGB, sticks := p.rec.MemoryGB, p.rec.MemorySticks
	if validMemory(a.MemoryGB, a.MemorySticks) {
		memGB, sticks = a.MemoryGB, a.MemorySticks
	}
	mem := n.Parts[builder.Memory]
	mem.Want = fmt.Sprintf("%d GB as %d × %d GB", memGB, sticks, memGB/sticks)
	n.Parts[builder.Memory] = mem
	ssd := n.Parts[builder.Storage]
	if split {
		ssd.Want = sizeOr(a.SSDGB, p.rec.SplitSSDGB) + " SSD for the system"
		ssd.Share = p.shares[builder.Storage] * 0.45
		n.Parts[SlotHDD] = PartNeed{Want: sizeOr(a.HDDGB, p.rec.HDDGB) + " hard disk for data", Query: defaultQueries[SlotHDD],
			Share: p.shares[builder.Storage] * 0.55}
	} else {
		ssd.Want = sizeOr(a.SSDGB, p.rec.SSDGB) + " NVMe SSD"
	}
	n.Parts[builder.Storage] = ssd
	return n.Normalize()
}

func sizeOr(gb, fallback int) string {
	if gb >= minDriveGB && gb <= maxDriveGB {
		return sizeText(gb)
	}
	return sizeText(fallback)
}
