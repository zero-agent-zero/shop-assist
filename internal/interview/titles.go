package interview

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"shop-assist/internal/builder"
	"shop-assist/internal/shop"
)

// Brand groups: the parts whose maker the visitor may choose from the brands
// found in live shop results.
const (
	groupBoard  = "motherboard"
	groupMemory = "memory"
	groupSSD    = "ssd"
	groupHDD    = "hdd"
)

// brandGroups lists the groups in the order the steps show them.
var brandGroups = []string{groupBoard, groupMemory, groupSSD, groupHDD}

// groupSlot is the build slot a brand group chooses for.
var groupSlot = map[string]builder.Category{
	groupBoard: builder.Motherboard, groupMemory: builder.Memory, groupSSD: builder.Storage, groupHDD: SlotHDD,
}

// brand is a maker the steps can offer: a display name and the lower-case
// words that name it in a Persian or English shop title.
type brand struct {
	id    string
	name  string
	words []string
}

// Brand words are matched on padded, normalized text (see titleText), so a
// short word such as " wd " must stand alone.
var (
	brandASUS     = brand{"asus", "ASUS", []string{"asus", "ایسوس"}}
	brandMSI      = brand{"msi", "MSI", []string{" msi ", "ام اس آی", "ام اس ای"}}
	brandGigabyte = brand{"gigabyte", "Gigabyte", []string{"gigabyte", "aorus", "مادربرد گیگابایت"}}
	brandASRock   = brand{"asrock", "ASRock", []string{"asrock", "ازراک", "ای اس راک", "اذراک"}}
	brandBiostar  = brand{"biostar", "Biostar", []string{"biostar", "بایوستار", "بایواستار"}}
	brandKingston = brand{"kingston", "Kingston", []string{"kingston", "کینگستون"}}
	brandCorsair  = brand{"corsair", "Corsair", []string{"corsair", "کورسیر"}}
	brandGSkill   = brand{"gskill", "G.Skill", []string{"g.skill", "gskill", "g skill", "جی اسکیل", "جی.اسکیل"}}
	brandTeam     = brand{"teamgroup", "TeamGroup", []string{"teamgroup", "team group", "t-force", "tforce", "تیم گروپ", "تیم گروه"}}
	brandADATA    = brand{"adata", "ADATA", []string{"adata", "xpg", "ای دیتا", "ایدیتا"}}
	brandCrucial  = brand{"crucial", "Crucial", []string{"crucial", "کروشیال"}}
	brandPatriot  = brand{"patriot", "Patriot", []string{"patriot", "پاتریوت"}}
	brandLexar    = brand{"lexar", "Lexar", []string{"lexar", "لکسار"}}
	brandApacer   = brand{"apacer", "Apacer", []string{"apacer", "اپیسر"}}
	brandSilicon  = brand{"siliconpower", "Silicon Power", []string{"silicon power", "سیلیکون پاور"}}
	brandSamsung  = brand{"samsung", "Samsung", []string{"samsung", "سامسونگ"}}
	brandWD       = brand{"wd", "WD", []string{"western digital", " wd ", "وسترن دیجیتال"}}
	brandTranscnd = brand{"transcend", "Transcend", []string{"transcend", "ترنسند"}}
	brandHiksemi  = brand{"hiksemi", "Hiksemi", []string{"hiksemi", "هایک سمی", "هایکسمی"}}
	brandPNY      = brand{"pny", "PNY", []string{" pny ", "پی ان وای"}}
	brandNetac    = brand{"netac", "Netac", []string{"netac", "نتاک"}}
	brandTwinmos  = brand{"twinmos", "Twinmos", []string{"twinmos", "توین موس", "تویین موس"}}
	brandSeagate  = brand{"seagate", "Seagate", []string{"seagate", "سیگیت"}}
	brandToshiba  = brand{"toshiba", "Toshiba", []string{"toshiba", "توشیبا"}}
	brandHGST     = brand{"hgst", "HGST", []string{"hgst", "hitachi", "هیتاچی"}}
	brandKioxia   = brand{"kioxia", "Kioxia", []string{"kioxia", "کیوکسیا"}}
	brandFater    = brand{"fater", "Fater", []string{"fater", "فاطر"}}
	brandKingmax  = brand{"kingmax", "Kingmax", []string{"kingmax", "کینگ مکس", "کینگمکس"}}
	brandAcer     = brand{"acer", "Acer", []string{" acer ", "ایسر"}}
)

// brandTable lists the brands each group may offer, in no particular order.
var brandTable = map[string][]brand{
	groupBoard: {brandASUS, brandMSI, brandGigabyte, brandASRock, brandBiostar, brandFater},
	groupMemory: {brandKingston, brandCorsair, brandGSkill, brandTeam, brandADATA, brandCrucial, brandPatriot, brandLexar, brandApacer,
		brandSilicon, brandSamsung, brandTwinmos, brandKingmax, brandAcer},
	groupSSD: {brandSamsung, brandWD, brandKingston, brandCrucial, brandADATA, brandLexar, brandTeam, brandSilicon, brandTranscnd,
		brandHiksemi, brandPatriot, brandApacer, brandPNY, brandNetac, brandTwinmos, brandKioxia, brandCorsair, brandSeagate},
	groupHDD: {brandSeagate, brandWD, brandToshiba, brandHGST},
}

// normGroupBrand returns id when it is one of the group's brands, else "".
func normGroupBrand(group, id string) string {
	id = strings.ToLower(strings.TrimSpace(id))
	if slices.ContainsFunc(brandTable[group], func(b brand) bool { return b.id == id }) {
		return id
	}
	return ""
}

func groupBrand(group, id string) (brand, bool) {
	i := slices.IndexFunc(brandTable[group], func(b brand) bool { return b.id == id })
	if i < 0 {
		return brand{}, false
	}
	return brandTable[group][i], true
}

var digitFolder = strings.NewReplacer(
	"۰", "0", "۱", "1", "۲", "2", "۳", "3", "۴", "4", "۵", "5", "۶", "6", "۷", "7", "۸", "8", "۹", "9",
	"٠", "0", "١", "1", "٢", "2", "٣", "3", "٤", "4", "٥", "5", "٦", "6", "٧", "7", "٨", "8", "٩", "9",
	"ي", "ی", "ك", "ک", "‌", " ", "(", " ", ")", " ", ",", " ", "،", " ", "/", " ",
)

// titleText is a product's Persian and English titles, lower-cased, with
// Latin digits and single spaces, padded with a space on both sides.
func titleText(p shop.Listing) string {
	text := strings.ToLower(digitFolder.Replace(p.Title + " " + p.TitleEn))
	return " " + strings.Join(strings.Fields(text), " ") + " "
}

func namesBrand(b brand, text string) bool {
	return slices.ContainsFunc(b.words, func(w string) bool { return strings.Contains(text, w) })
}

// brandOf is the id of the group's brand a title names, or "" for none or
// more than one.
func brandOf(group, text string) string {
	var ids, words []string
	for _, b := range brandTable[group] {
		longest := ""
		for _, w := range b.words {
			if t := strings.TrimSpace(w); strings.Contains(text, w) && len(t) > len(longest) {
				longest = t
			}
		}
		if longest != "" {
			ids, words = append(ids, b.id), append(words, longest)
		}
	}
	// A name inside another brand's name ("اچ پی" in "اچ پی ای") is not its own mention.
	found := ""
	for i, id := range ids {
		if slices.ContainsFunc(words, func(other string) bool { return other != words[i] && strings.Contains(other, words[i]) }) {
			continue
		}
		if found != "" {
			return ""
		}
		found = id
	}
	return found
}

var (
	sizePattern   = regexp.MustCompile(`(\d+(?:\.\d+)?) ?(tb|ترابایت|ترا بایت|gb|گیگابایت|گیگ)(?:[^a-z]|$)`)
	kitPattern    = regexp.MustCompile(`(\d) ?[x×*] ?(\d+) ?(?:gb|گیگ)`)
	kitPattern2   = regexp.MustCompile(`(\d+) ?(?:gb|گیگ)[^ ]* ?[x×*] ?(\d)(?:[^\d]|$)`)
	externalWords = []string{"اکسترنال", "external", "portable", "قابل حمل", "باکس هارد", "قاب هارد"}
)

// capacityGB is the first size a title names in GB (1 TB = 1000), or 0.
func capacityGB(text string) int {
	m := sizePattern.FindStringSubmatch(text)
	if m == nil {
		return 0
	}
	value, err := strconv.ParseFloat(m[1], 64)
	if err != nil || value <= 0 {
		return 0
	}
	if m[2] == "tb" || strings.HasPrefix(m[2], "ترا") {
		value *= 1000
	}
	return int(value + 0.5)
}

// memoryPack reads a memory title: how many sticks one pack holds and the
// size of one stick. Zero size means the title names none.
func memoryPack(text string) (sticks, stickGB int) {
	if m := kitPattern.FindStringSubmatch(text); m != nil {
		sticks, _ = strconv.Atoi(m[1])
		stickGB, _ = strconv.Atoi(m[2])
		if sticks > 0 && stickGB > 0 {
			return sticks, stickGB
		}
	}
	if m := kitPattern2.FindStringSubmatch(text); m != nil {
		stickGB, _ = strconv.Atoi(m[1])
		sticks, _ = strconv.Atoi(m[2])
		if sticks > 0 && stickGB > 0 {
			return sticks, stickGB
		}
	}
	total := capacityGB(text)
	if total == 0 {
		return 0, 0
	}
	if strings.Contains(text, "دو کاناله") || strings.Contains(text, "dual channel") || strings.Contains(text, "دوکاناله") {
		return 2, total / 2
	}
	return 1, total
}

// driveTypeOf reads a drive title: "HDD" for the hard-disk slot, else NVME
// or SATA when the title says so, else "".
func driveTypeOf(slot builder.Category, text string) string {
	if slot == SlotHDD {
		return "HDD"
	}
	switch {
	case strings.Contains(text, "nvme") || strings.Contains(text, "pcie") || strings.Contains(text, "pci-e") ||
		strings.Contains(text, "m.2") && !strings.Contains(text, "sata"):
		return "NVME"
	case strings.Contains(text, "sata"):
		return "SATA"
	}
	return ""
}

func isExternal(text string) bool {
	return slices.ContainsFunc(externalWords, func(w string) bool { return strings.Contains(text, w) })
}

// otherMemory names laptop and server memory, which no desktop board takes.
var otherMemory = []string{"لپ تاپ", "لپتاپ", "laptop", "so-dimm", "sodimm", "so dimm", "رم سرور", "rdimm"}

// fitsSlot reports whether a product suits a slot by its title alone: not
// laptop or server memory, not an external drive, and on the hard-disk slot
// not an SSD.
func fitsSlot(slot builder.Category, text string) bool {
	if slot == builder.Memory {
		return !slices.ContainsFunc(otherMemory, func(w string) bool { return strings.Contains(text, w) })
	}
	if categoryOf(slot) != builder.Storage {
		return true
	}
	if isExternal(text) {
		return false
	}
	if slot == SlotHDD {
		return !strings.Contains(text, "ssd") && !strings.Contains(text, "اس اس دی") && !strings.Contains(text, "حافظه جامد")
	}
	return true
}
