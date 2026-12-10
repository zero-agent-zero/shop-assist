package interview

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"shop-assist/internal/builder"
	"shop-assist/internal/pricing"
	"shop-assist/internal/specread"
)

func TestTitleParsing(t *testing.T) {
	text := func(fa, en string) string { return titleText(pricing.Product{Title: fa, TitleEn: en}) }
	cases := []struct {
		text           string
		capacity       int
		sticks, stick  int
		ssd, hdd, mem  string
		board          string
		external, isHD bool
	}{
		{text: text("اس اس دی سامسونگ مدل 980 ظرفیت ۱ ترابایت", "Samsung 980 1TB NVMe SSD"), capacity: 1000, sticks: 1, stick: 1000, ssd: "samsung"},
		{text: text("حافظه SSD وسترن دیجیتال ظرفیت 512 گیگابایت", ""), capacity: 512, sticks: 1, stick: 512, ssd: "wd"},
		{text: text("هارد دیسک اینترنال سیگیت مدل BarraCuda ظرفیت 2 ترابایت", "Seagate BarraCuda 2TB HDD"), capacity: 2000, sticks: 1, stick: 2000, hdd: "seagate"},
		{text: text("هارد اکسترنال توشیبا ظرفیت 1 ترابایت", ""), capacity: 1000, sticks: 1, stick: 1000, hdd: "toshiba", external: true},
		{text: text("رم کامپیوتر کورسیر دو کاناله مدل Vengeance DDR5 ظرفیت 32 گیگابایت", ""), capacity: 32, sticks: 2, stick: 16, mem: "corsair"},
		{text: text("رم کامپیوتر جی اسکیل", "G.Skill Trident Z5 32GB (2x16GB) DDR5"), capacity: 32, sticks: 2, stick: 16, mem: "gskill"},
		{text: text("رم کامپیوتر کینگستون مدل Fury Beast DDR4 3200 ظرفیت 8 گیگابایت", ""), capacity: 8, sticks: 1, stick: 8, mem: "kingston"},
		{text: text("رم کامپیوتر کینگ‌مکس DDR5 تک کاناله 8 گیگابایت 4800 مگاهرتز", ""), capacity: 8, sticks: 1, stick: 8, mem: "kingmax"},
		{text: text("رم کامپیوتر 16 گیگابایتی DDR4 مدل A1", ""), capacity: 16, sticks: 1, stick: 16},
		{text: text("مادربرد فاطر مدل H610M-K DDR4", ""), board: "fater"},
		{text: text("مادربرد ایسوس مدل TUF GAMING B650-PLUS", ""), board: "asus"},
		{text: text("مادربرد گیگابایت مدل B650 AORUS ELITE", ""), board: "gigabyte"},
		{text: text("مادربرد ام اس آی مدل MAG B650 TOMAHAWK", "MSI MAG B650 TOMAHAWK"), board: "msi"},
	}
	for i, c := range cases {
		if got := capacityGB(c.text); got != c.capacity {
			t.Errorf("%d: capacity %d, want %d", i, got, c.capacity)
		}
		if c.board == "" {
			if sticks, stick := memoryPack(c.text); sticks != c.sticks || stick != c.stick {
				t.Errorf("%d: pack %d×%d, want %d×%d", i, sticks, stick, c.sticks, c.stick)
			}
		}
		for group, want := range map[string]string{groupSSD: c.ssd, groupHDD: c.hdd, groupMemory: c.mem, groupBoard: c.board} {
			if want != "" && brandOf(group, c.text) != want {
				t.Errorf("%d: %s brand %q, want %q", i, group, brandOf(group, c.text), want)
			}
		}
		if isExternal(c.text) != c.external {
			t.Errorf("%d: external %v", i, !c.external)
		}
	}
	if driveTypeOf(builder.Storage, text("", "Samsung 980 1TB NVMe SSD")) != "NVME" ||
		driveTypeOf(builder.Storage, text("", "Samsung 870 EVO 500GB SATA SSD")) != "SATA" ||
		driveTypeOf(SlotHDD, text("", "Seagate 2TB")) != "HDD" {
		t.Error("drive types")
	}
	if fitsSlot(SlotHDD, text("حافظه اس اس دی", "")) || !fitsSlot(SlotHDD, text("هارد دیسک", "")) {
		t.Error("an SSD fits the hard-disk slot, or a hard disk does not")
	}
}

func TestNeedsFromStorageAndMemory(t *testing.T) {
	n, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p", BudgetTomans: 80_000_000, Storage: "ssd_hdd",
		SSDGB: 512, HDDGB: 2000, HDDBrand: "Seagate", SSDBrand: "nope", MemoryGB: 32, MemorySticks: 4, BoardBrand: "msi"})
	if err != nil {
		t.Fatal(err)
	}
	if n.Storage != StorageSplit || n.SSDGB != 512 || n.HDDGB != 2000 || n.HDDBrand != "seagate" || n.SSDBrand != "" ||
		n.MemoryGB != 32 || n.MemorySticks != 4 || n.BoardBrand != "msi" {
		t.Fatalf("%+v", n)
	}
	hdd, ok := n.Parts[SlotHDD]
	if !ok || hdd.Query != defaultQueries[SlotHDD] || !strings.Contains(hdd.Want, "2 TB") ||
		!strings.Contains(n.Parts[builder.Storage].Want, "512 GB") || !strings.Contains(n.Parts[builder.Memory].Want, "4 × 8 GB") {
		t.Fatalf("parts %+v", n.Parts)
	}
	if hdd.Share <= 0 || n.Parts[builder.Storage].Share <= 0 {
		t.Fatal("drive shares")
	}
	// An all-SSD build has one drive; a layout the steps do not offer is dropped.
	one, err := NeedsFrom(Answers{Use: "office", BudgetTomans: 40_000_000, HDDGB: 2000, HDDBrand: "wd", MemoryGB: 16, MemorySticks: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := one.Parts[SlotHDD]; ok || one.HDDGB != 0 || one.HDDBrand != "" || one.MemoryGB != 0 || one.Storage != StorageSSD {
		t.Fatalf("%+v", one)
	}
	if !strings.Contains(one.Parts[builder.Memory].Want, "16 GB as 2 × 8 GB") {
		t.Fatalf("want %q", one.Parts[builder.Memory].Want)
	}
	if r, _ := Recommend("work", "video"); r.MemoryGB != 32 || r.MemorySticks != 2 || r.HDDGB != 4000 {
		t.Fatalf("recommend %+v", r)
	}
}

// sizedRig is baseParts without memory and drives, plus titled memory and
// drives in their searches.
func sizedRig(t *testing.T) (*rig, map[string]int64) {
	t.Helper()
	var parts []fixturePart
	for _, p := range baseParts() {
		if p.part.Category != builder.Memory && p.part.Category != builder.Storage {
			parts = append(parts, p)
		}
	}
	r := newRig(parts)
	ids := map[string]int64{}
	add := func(key string, slot builder.Category, id int64, fa, en string, price int64, specs builder.Specs) {
		product := pricing.Product{ID: id, Title: fa, TitleEn: en, PriceTomans: &price, InStock: true}
		r.prices.products[id] = product
		q := defaultQueries[slot]
		r.prices.searches[q] = append(r.prices.searches[q], product)
		r.reader.results[id] = specread.Result{Specs: specs, AIFields: builder.PresentFields(specs), MatchesCategory: true}
		ids[key] = id
	}
	add("kit", builder.Memory, 9101, "رم کامپیوتر کورسیر", "Corsair Vengeance 16GB (2x8GB) DDR5", 3_500_000, builder.Specs{Memory: "DDR5", StickGB: 8, Sticks: 2})
	add("stick8", builder.Memory, 9102, "رم کامپیوتر کینگستون ظرفیت 8 گیگابایت", "Kingston Fury 8GB DDR5", 1_500_000, builder.Specs{Memory: "DDR5"})
	add("stick32", builder.Memory, 9103, "رم کامپیوتر کینگستون ظرفیت 32 گیگابایت", "Kingston Fury 32GB DDR5", 5_000_000, builder.Specs{Memory: "DDR5", StickGB: 32, Sticks: 1})
	add("ssd512", builder.Storage, 9201, "اس اس دی سامسونگ ظرفیت 512 گیگابایت", "Samsung 980 512GB NVMe SSD", 2_000_000, builder.Specs{})
	add("ssd1t", builder.Storage, 9202, "اس اس دی سامسونگ ظرفیت 1 ترابایت", "Samsung 980 1TB NVMe SSD", 4_000_000, builder.Specs{})
	add("hdd2t", SlotHDD, 9301, "هارد دیسک اینترنال سیگیت ظرفیت 2 ترابایت", "Seagate BarraCuda 2TB", 2_500_000, builder.Specs{})
	add("hdd1t", SlotHDD, 9302, "هارد دیسک اینترنال وسترن دیجیتال ظرفیت 1 ترابایت", "WD Blue 1TB", 1_800_000, builder.Specs{})
	add("hddExt", SlotHDD, 9303, "هارد اکسترنال سیگیت ظرفیت 2 ترابایت", "Seagate Expansion 2TB", 2_200_000, builder.Specs{})
	return r, ids
}

func TestSuggestSplitDrivesAndMemoryCount(t *testing.T) {
	r, ids := sizedRig(t)
	id := func(key string) string { return "d:" + strconv.FormatInt(ids[key], 10) }
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks,
		string(builder.Memory), id("stick8"), string(builder.Storage), id("ssd512"), string(SlotHDD), id("hdd2t")),
		nil)}
	n, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p", BudgetTomans: 80_000_000, Storage: StorageSplit,
		SSDGB: 512, HDDGB: 2000, HDDBrand: "seagate", MemoryGB: 16, MemorySticks: 2})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.run(t, n)
	if err != nil {
		t.Fatal(err)
	}
	payload := r.chat.calls["Step: pick"][0][1].Content
	for _, gone := range []string{strconv.FormatInt(ids["ssd1t"], 10), strconv.FormatInt(ids["hdd1t"], 10), strconv.FormatInt(ids["hddExt"], 10), strconv.FormatInt(ids["stick32"], 10)} {
		if strings.Contains(payload, gone) {
			t.Errorf("payload offers %s: %s", gone, payload)
		}
	}
	if !strings.Contains(payload, `"priceTomans":3000000,"count":2`) || !strings.Contains(payload, `"storage#1"`) {
		t.Fatalf("payload: %s", payload)
	}
	if !strings.Contains(r.chat.calls["Step: pick"][0][0].Content, "storage#1") {
		t.Fatal("prompt does not explain the second drive")
	}
	at := slices.Index(res.Slots, builder.Storage)
	if len(res.Slots) != 9 || len(res.Selections) != 9 || at < 0 || slices.Index(res.Slots, SlotHDD) != at+1 {
		t.Fatalf("slots %v", res.Slots)
	}
	ssd, hdd := res.Selections[at], res.Selections[at+1]
	if ssd.Category != builder.Storage || hdd.Category != builder.Storage ||
		ssd.Specs.DriveType != "NVME" || ssd.Specs.CapacityGB != 512 || hdd.Specs.DriveType != "HDD" || hdd.Specs.CapacityGB != 2000 {
		t.Fatalf("drives %+v %+v", ssd.Specs, hdd.Specs)
	}
	mem := selectionFor(res, builder.Memory)
	if mem.Quantity != 2 || mem.Specs.StickGB != 8 || mem.Specs.Sticks != 1 {
		t.Fatalf("memory %+v", mem)
	}
	var sum int64
	for _, s := range res.Selections {
		sum += *s.LineTomans()
	}
	if res.TotalTomans != sum {
		t.Fatalf("total %d, lines %d", res.TotalTomans, sum)
	}
	if res.Why[SlotHDD] == "" {
		t.Fatal("no reason for the second drive")
	}
}

func TestSuggestRepairsMemorySlots(t *testing.T) {
	r, ids := sizedRig(t)
	// The picked board has two RAM slots; four sticks need the other.
	r.reader.results[dkID("mb-b650")] = specread.Result{Specs: builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "ATX", MemorySlots: 2}, MatchesCategory: true}
	r.reader.results[dkID("mb-a620")] = specread.Result{Specs: builder.Specs{Socket: "AM5", Memory: "DDR5", FormFactor: "MATX", MemorySlots: 4}, MatchesCategory: true}
	r.chat.replies["Step: pick"] = []string{pickReply(with(goodPicks,
		string(builder.Memory), "d:"+strconv.FormatInt(ids["stick8"], 10), string(builder.Storage), "d:"+strconv.FormatInt(ids["ssd1t"], 10)), nil)}
	n, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p", BudgetTomans: 80_000_000, MemoryGB: 32, MemorySticks: 4, SSDGB: 1000})
	if err != nil {
		t.Fatal(err)
	}
	res, err := r.run(t, n)
	if err != nil {
		t.Fatal(err)
	}
	if b := selectionFor(res, builder.Motherboard); b.Specs.MemorySlots != 4 || selectionFor(res, builder.Memory).Quantity != 4 {
		t.Fatalf("board %+v, failures %v", b, res.Failures)
	}
	if slices.Contains(res.Failures, builder.RuleMemorySlots) || len(res.Slots) != 8 {
		t.Fatalf("failures %v slots %v", res.Failures, res.Slots)
	}
}

func TestSuggestChoiceUnavailable(t *testing.T) {
	r, _ := sizedRig(t)
	n, err := NeedsFrom(Answers{Use: "gaming", Detail: "1080p", BudgetTomans: 80_000_000, SSDGB: 4000})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.run(t, n); !errors.Is(err, ErrChoiceUnavailable) {
		t.Fatalf("err %v", err)
	}
	// The second search names the size.
	if !slices.Contains(r.prices.queries, defaultQueries[builder.Storage]+" 4 ترابایت") {
		t.Fatalf("queries %v", r.prices.queries)
	}
}

func TestChoicesFromLiveResults(t *testing.T) {
	r, _ := sizedRig(t)
	got, err := r.suggester().Choices(context.Background(), "gaming", "1440p")
	if err != nil {
		t.Fatal(err)
	}
	if got.Recommended.MemoryGB != 32 || got.Recommended.MemorySticks != 2 {
		t.Fatalf("recommended %+v", got.Recommended)
	}
	ids := func(g string) []string {
		var out []string
		for _, b := range got.Groups[g].Brands {
			out = append(out, b.ID)
		}
		return out
	}
	if !slices.Equal(ids(groupHDD), []string{"seagate", "wd"}) || !slices.Equal(ids(groupSSD), []string{"samsung"}) ||
		!slices.Equal(ids(groupMemory), []string{"kingston", "corsair"}) || len(ids(groupBoard)) != 0 {
		t.Fatalf("brands %+v", got.Groups)
	}
	if !slices.Equal(got.Groups[groupHDD].Offers, []DriveOffer{
		{Brand: "wd", CapacityGB: 1000, FromTomans: 1_800_000}, {Brand: "seagate", CapacityGB: 2000, FromTomans: 2_500_000}}) {
		t.Fatalf("hdd offers %+v", got.Groups[groupHDD].Offers)
	}
	if len(got.Groups[groupSSD].Offers) != 2 || got.Groups[groupMemory].Offers != nil {
		t.Fatalf("offers %+v", got.Groups)
	}
	if _, err := r.suggester().Choices(context.Background(), "mining", ""); !errors.Is(err, ErrInvalidAnswers) {
		t.Fatalf("bad use: %v", err)
	}
	r.prices.searchErr = errors.New("down")
	if _, err := r.suggester().Choices(context.Background(), "office", ""); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("down: %v", err)
	}
}
