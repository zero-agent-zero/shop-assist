package specparse

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"shop-assist/internal/builder"
)

// platform is what a chipset fixes: the socket, and the memory type when the
// chipset takes only one.
type platform struct{ socket, memory string }

// chipsets maps a desktop chipset to its platform. LGA1700 boards come in
// DDR4 and DDR5 versions, and 100/200-series ones in DDR3 and DDR4, so their
// memory is left open.
var chipsets = func() map[string]platform {
	out := map[string]platform{}
	for p, names := range map[platform]string{
		{"LGA1155", ""}:     "H61 B75 H67 P67 Z68 H77 Z75 Z77",
		{"LGA1150", ""}:     "H81 B85 H87 Z87 H97 Z97",
		{"LGA1151", ""}:     "H110 B150 H170 Z170 B250 H270 Z270",
		{"LGA1151", "DDR4"}: "H310 B360 B365 H370 Z370 Z390",
		{"LGA1200", "DDR4"}: "H410 B460 H470 Z490 H510 B560 H570 Z590",
		{"LGA1700", ""}:     "H610 B660 H670 Z690 B760 H770 Z790",
		{"LGA1851", "DDR5"}: "H810 B860 Z890",
		{"AM4", "DDR4"}:     "A320 B350 X370 B450 X470 A520 B550 X570",
		{"AM5", "DDR5"}:     "A620 B650 X670 B840 B850 X870",
	} {
		for _, name := range strings.Fields(names) {
			out[name] = p
		}
	}
	return out
}()

var (
	chipsetName = regexp.MustCompile(`(?:^|[^A-Z0-9])([ABHPXZ][0-9]{2,3})(?:[^0-9]|$)`)
	// "B760M": the letter after the chipset is the board's size.
	microATX = regexp.MustCompile(`(?:^|[^A-Z0-9])[ABHPXZ][0-9]{2,3}M(?:[^A-Z0-9]|$)`)
	ddrName  = regexp.MustCompile(`(?:^|[^A-Z0-9])D(?:DR)?([345])(?:[^A-Z0-9]|$)`)
	ddrWord  = regexp.MustCompile(`DDR ?([345])(?:[^A-Z0-9]|$)`)
	driveGB  = regexp.MustCompile(`ظرفیت (\S+ ?(?:ترابایت|گیگابایت|TB|GB))`)
	sizeGB   = regexp.MustCompile(`([0-9]+) ?(?:GB|گیگابایت)`)
	// "Core i5 12400F", "i3-12100F", "CORE i7 14700 K"
	intelCore = regexp.MustCompile(`(?:^|[^A-Z0-9])I[3579][ -]*([0-9]{4,5}) ?(KS|KF|K|F|T|S|[A-Z]{1,3})?(?:[^A-Z0-9]|$)`)
	// "Core Ultra 7 265K"
	intelUltra = regexp.MustCompile(`ULTRA[ -]*[3579][ -]*(2[0-9]{2}) ?([A-Z]{1,3})?(?:[^A-Z0-9]|$)`)
	// "Ryzen 5 5600X", "Ryzen 7 7800X3D"
	ryzen = regexp.MustCompile(`RYZEN[ -]*(?:[3579][ -]*)?([1-9][0-9]{3}) ?(X3D|XT|GT|GE|G|X|F|E|[A-Z]{1,3})?(?:[^A-Z0-9]|$)`)
)

// FromTitle reads what a title fixes: a board's socket, memory type and size, a
// CPU family's socket and whether it has built-in graphics, the generation and
// size of a single memory stick, and a drive's kind and size. Shops' tables often leave
// these out, and without them parts that cannot work together look like an open
// question. It returns no field a title leaves in doubt: two platforms named,
// or a laptop, server or workstation model.
func FromTitle(category builder.Category, title string) builder.Specs {
	title = strings.ToUpper(latinDigits(title))
	switch category {
	case builder.Motherboard:
		return boardFromTitle(title)
	case builder.CPU:
		return cpuFromTitle(title)
	case builder.Memory:
		return memoryFromTitle(title)
	case builder.Storage:
		return driveFromTitle(title)
	}
	return builder.Specs{}
}

func memoryFromTitle(title string) builder.Specs {
	out := builder.Specs{Memory: onlyDDR(ddrWord, title)}
	// A pack of two may be named by one stick's size or by both.
	if strings.Contains(title, "تک کاناله") || strings.Contains(title, "تک\u200cکاناله") {
		if sizes := sizeGB.FindAllStringSubmatch(title, -1); len(sizes) == 1 {
			out.StickGB, _ = strconv.Atoi(sizes[0][1])
			out.Sticks = 1
		}
	}
	return builder.KnownSpecs(builder.Memory, out)
}

// onlyDDR returns the memory type a title names, unless it names two.
func onlyDDR(re *regexp.Regexp, title string) string {
	found := ""
	for _, m := range re.FindAllStringSubmatch(title, -1) {
		if found != "" && found != "DDR"+m[1] {
			return ""
		}
		found = "DDR" + m[1]
	}
	return found
}

func driveFromTitle(title string) builder.Specs {
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(title, w) })
	}
	ssd, hdd := has("SSD", "اس اس دی"), has("HDD", "هارد دیسک", "هارددیسک")
	nvme, sata := has("NVME", "PCIE", "PCI-E"), has("SATA")
	var out builder.Specs
	switch {
	case hdd && !ssd && !nvme:
		out.DriveType = "HDD"
	case ssd && nvme && !sata:
		out.DriveType = "NVME"
	case ssd && sata && !nvme:
		out.DriveType = "SATA"
	}
	if sizes := driveGB.FindAllStringSubmatch(title, -1); len(sizes) == 1 {
		out.CapacityGB = capacityGB(strings.ToLower(sizes[0][1]))
	}
	return builder.KnownSpecs(builder.Storage, out)
}

func boardFromTitle(title string) builder.Specs {
	var found platform
	for _, m := range chipsetName.FindAllStringSubmatch(title, -1) {
		p, ok := chipsets[m[1]]
		if !ok || p == found {
			continue
		}
		if found != (platform{}) {
			return builder.Specs{}
		}
		found = p
	}
	if found == (platform{}) {
		return builder.Specs{}
	}
	out := builder.Specs{Socket: found.socket, Memory: cmp.Or(found.memory, onlyDDR(ddrName, title))}
	if microATX.MatchString(title) && !strings.Contains(title, "ITX") {
		out.FormFactor = "MATX"
	}
	return out
}

func cpuFromTitle(title string) builder.Specs {
	if strings.Contains(title, "THREADRIPPER") || strings.Contains(title, "XEON") {
		return builder.Specs{}
	}
	graphics := func(socket string, has bool) builder.Specs {
		return builder.Specs{Socket: socket, IntegratedGraphics: &has}
	}
	if m := intelCore.FindStringSubmatch(title); m != nil {
		socket := map[string]string{"2": "LGA1155", "3": "LGA1155", "4": "LGA1150", "6": "LGA1151", "7": "LGA1151", "8": "LGA1151",
			"9": "LGA1151", "10": "LGA1200", "11": "LGA1200", "12": "LGA1700", "13": "LGA1700", "14": "LGA1700"}[m[1][:len(m[1])-3]]
		switch m[2] {
		case "", "K", "KS", "T", "S":
			if socket != "" {
				return graphics(socket, true)
			}
		case "F", "KF":
			if socket != "" {
				return graphics(socket, false)
			}
		}
		return builder.Specs{} // X, XE: LGA2066; H, U, HX and so on: laptops
	}
	if m := intelUltra.FindStringSubmatch(title); m != nil {
		switch m[2] {
		case "", "K", "T":
			return graphics("LGA1851", true)
		case "F", "KF":
			return graphics("LGA1851", false)
		}
		return builder.Specs{}
	}
	if m := ryzen.FindStringSubmatch(title); m != nil {
		am4 := m[1][0] <= '5'
		switch m[2] {
		case "", "X", "XT", "X3D", "E", "GT":
			switch {
			case am4:
				return graphics("AM4", false)
			case m[1][0] == '7' || m[1][0] == '9':
				return graphics("AM5", true)
			case m[1][0] == '8':
				return builder.Specs{Socket: "AM5"}
			}
		case "F":
			if m[1][0] >= '7' {
				return graphics("AM5", false)
			}
		case "G", "GE":
			if am4 {
				return graphics("AM4", true)
			}
			if m[1][0] >= '7' {
				return graphics("AM5", true)
			}
		}
	}
	return builder.Specs{}
}

// CPUModel names the desktop CPU in a title ("12400F", "ULTRA 265K",
// "RYZEN 5600X"), whatever its packaging: a boxed and a tray CPU are one
// model. It is empty when the title names no model it knows.
func CPUModel(title string) string {
	title = strings.ToUpper(latinDigits(title))
	for prefix, pattern := range map[string]*regexp.Regexp{"": intelCore, "ULTRA ": intelUltra, "RYZEN ": ryzen} {
		if m := pattern.FindStringSubmatch(title); m != nil {
			return prefix + m[1] + m[2]
		}
	}
	return ""
}
