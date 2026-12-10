package builder

import "testing"

func spec(s Selection, specs Specs) Selection { s.Specs = specs; return s }

func checkFor(t *testing.T, sels []Selection, rule string) Check {
	t.Helper()
	for _, c := range CheckCompatibility(sels) {
		if c.Rule == rule {
			return c
		}
	}
	t.Fatalf("no %s check", rule)
	return Check{}
}

func TestNewSpecFieldsKeptPerCategory(t *testing.T) {
	got := KnownSpecs(Memory, Specs{StickGB: 8, Sticks: 2, MemorySlots: 4, DriveType: "nvme"})
	if got.StickGB != 8 || got.Sticks != 2 || got.MemorySlots != 0 || got.DriveType != "" {
		t.Fatalf("memory %+v", got)
	}
	got = KnownSpecs(Motherboard, Specs{MemorySlots: 4, M2Slots: 2, CapacityGB: 1000})
	if got.MemorySlots != 4 || got.M2Slots != 2 || got.CapacityGB != 0 {
		t.Fatalf("board %+v", got)
	}
	got = KnownSpecs(Storage, Specs{DriveType: "nvme", CapacityGB: 1000})
	if got.DriveType != "NVME" || got.CapacityGB != 1000 {
		t.Fatalf("storage %+v", got)
	}
	for name, bad := range map[string]Specs{
		"drive type": {DriveType: "floppy"}, "tiny drive": {CapacityGB: 4},
		"huge stick": {StickGB: 512}, "many sticks": {Sticks: 9}, "slots": {MemorySlots: 20},
	} {
		cat := Storage
		if bad.StickGB != 0 || bad.Sticks != 0 {
			cat = Memory
		}
		if bad.MemorySlots != 0 {
			cat = Motherboard
		}
		if k := KnownSpecs(cat, bad); len(PresentFields(k)) != 0 {
			t.Errorf("%s kept: %+v", name, k)
		}
	}
	if CategoryFields(Storage)[0] != "driveType" || len(CategoryFields(Storage)) != 2 {
		t.Fatalf("storage fields %v", CategoryFields(Storage))
	}
	if err := ValidateSelections([]Selection{spec(custom(Memory), Specs{Memory: "DDR4", StickGB: 8, Sticks: 2})}); err != nil {
		t.Fatal(err)
	}
	if ValidateSelections([]Selection{spec(custom(CPU), Specs{CapacityGB: 1000})}) == nil {
		t.Fatal("capacity on a CPU accepted")
	}
}

func TestMemorySlotsCheck(t *testing.T) {
	board := spec(custom(Motherboard), Specs{MemorySlots: 2})
	kit := spec(custom(Memory), Specs{StickGB: 8, Sticks: 2})
	if c := checkFor(t, []Selection{board, kit}, RuleMemorySlots); c.Status != StatusMatch || c.Actual != "2" || c.Expected != "2" {
		t.Fatalf("one kit %+v", c)
	}
	if c := checkFor(t, []Selection{board, withQty(kit, 2)}, RuleMemorySlots); c.Status != StatusMismatch || c.Actual != "4" {
		t.Fatalf("two kits %+v", c)
	}
	unknown := spec(custom(Memory), Specs{StickGB: 8})
	if c := checkFor(t, []Selection{board, unknown}, RuleMemorySlots); c.Status != StatusInsufficient {
		t.Fatalf("unknown sticks %+v", c)
	}
}

func TestM2SlotsCheck(t *testing.T) {
	board := spec(custom(Motherboard), Specs{M2Slots: 1})
	nvme := spec(custom(Storage), Specs{DriveType: "NVME"})
	hdd := spec(custom(Storage), Specs{DriveType: "HDD"})
	if c := checkFor(t, []Selection{board, nvme, hdd}, RuleM2Slots); c.Status != StatusMatch || c.Actual != "1" {
		t.Fatalf("one nvme %+v", c)
	}
	if c := checkFor(t, []Selection{board, nvme, nvme}, RuleM2Slots); c.Status != StatusMismatch || c.Actual != "2" || c.Expected != "1" {
		t.Fatalf("two nvme %+v", c)
	}
	if c := checkFor(t, []Selection{board, nvme, custom(Storage)}, RuleM2Slots); c.Status != StatusInsufficient {
		t.Fatalf("unknown drive %+v", c)
	}
}
