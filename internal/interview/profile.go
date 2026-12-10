package interview

import (
	"errors"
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
}

// ErrInvalidAnswers means the use or detail is not one the steps offer.
var ErrInvalidAnswers = errors.New("invalid answers")

const maxNoteRunes = 300

type profile struct {
	graphics bool
	shares   map[builder.Category]float64
	want     map[builder.Category]string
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
		wants("6-core gaming CPU", "graphics card for 1080p high settings", "16 GB DDR4 or DDR5", "1 TB NVMe SSD")},
	"gaming/1440p": {true, shares(.17, .40, .10, .07, .07, .09, .06, .04),
		wants("fast gaming CPU", "graphics card for 1440p high settings", "32 GB", "1 TB NVMe SSD")},
	"gaming/4k": {true, shares(.17, .40, .10, .07, .07, .09, .06, .04),
		wants("fast gaming CPU", "high-end graphics card for 4K", "32 GB", "2 TB NVMe SSD")},
	"work/photo": {false, shares(.30, 0, .16, .18, .14, .08, .08, .06),
		wants("CPU with integrated graphics for photo editing", "", "32 GB", "fast NVMe SSD, 1 TB or more")},
	"work/video": {true, shares(.26, .24, .12, .12, .10, .07, .05, .04),
		wants("many-core CPU for video editing", "graphics card with good video encoding", "32 GB or more", "fast NVMe SSD, 2 TB")},
	"work/render": {true, shares(.26, .24, .12, .12, .10, .07, .05, .04),
		wants("many-core CPU for 3D rendering", "graphics card for GPU rendering", "32 GB or more", "fast NVMe SSD, 2 TB")},
	"work/ai": {true, shares(.18, .40, .10, .10, .08, .07, .04, .03),
		wants("modern CPU", "graphics card with as much VRAM as possible", "32 GB or more", "fast NVMe SSD, 2 TB")},
	"office": {false, shares(.30, 0, .18, .15, .15, .08, .09, .05),
		wants("CPU with integrated graphics for office work", "", "16 GB", "512 GB NVMe SSD")},
	"mixed": {true, shares(.20, .30, .12, .08, .08, .09, .07, .06),
		wants("balanced 6-core CPU", "mid-range graphics card", "16 GB or more", "1 TB NVMe SSD")},
}

var details = map[string][]string{
	"gaming": {"1080p", "1440p", "4k"},
	"work":   {"photo", "video", "render", "ai"},
	"office": nil,
	"mixed":  nil,
}

var defaultDetail = map[string]string{"gaming": "1080p", "work": "video"}

// NeedsFrom turns the guided answers into a normalized shopping list.
func NeedsFrom(a Answers) (Needs, error) {
	use := strings.ToLower(strings.TrimSpace(a.Use))
	detail := strings.ToLower(strings.TrimSpace(a.Detail))
	allowed, ok := details[use]
	if !ok {
		return Needs{}, ErrInvalidAnswers
	}
	key := use
	if allowed != nil {
		if detail == "" {
			detail = defaultDetail[use]
		}
		valid := false
		for _, d := range allowed {
			valid = valid || d == detail
		}
		if !valid {
			return Needs{}, ErrInvalidAnswers
		}
		key = use + "/" + detail
	} else if detail != "" {
		return Needs{}, ErrInvalidAnswers
	}
	p := profiles[key]
	// Office skips the brands step, so a brand chosen before the use changed is dropped.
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
	}
	for _, c := range builder.Categories {
		if c == builder.Graphics && !p.graphics {
			continue
		}
		n.Parts[c] = PartNeed{Want: p.want[c], Query: defaultQueries[c], Share: p.shares[c]}
	}
	return n.Normalize()
}
